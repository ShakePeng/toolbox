package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/ShakePeng/toolbox-plugins/sdk"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

// app 是整个界面的状态。字段都在主线程读写：view 与各种回调。
type app struct {
	logs           *logStore
	storePage      storeView
	localStorePage storeView
	// storeBusy 是全局插件操作锁（安装/卸载/旧版恢复），值为插件 ID 或 upgradeBusy。
	storeBusy    string
	storeConfirm *pluginConfirmation
	// devManifests 是 dev-plugins 热重载监听到的插件，优先级最高。
	devManifests   []sdk.Manifest
	devWatchStop   context.CancelFunc
	plugins        map[string]*devPlugin
	pluginCommands []builtinCommand
	stopPlugins    func()
	win            *mygo.Window
	tray           *mygo.Tray
	// trayItems 保存托盘菜单项，快捷键变更后更新对应的快捷键栏。
	trayItems []*mygo.MenuItem

	configPath string
	logView    *logPreview
	icon       *ui.Bitmap

	loading bool
	loadErr string
	section string // overview | ai | settings

	settings  Settings
	providers []Provider

	langSel string

	draft     *providerDraft
	aiDraft   *aiSupplierDraft
	aiTest    *supplierTest
	recording string
	// configModal 表示功能配置弹窗打开的类型：translate / screenshot / launcher-hotkey，
	// 空串表示没有打开。截图和翻译不再有独立页面，配置都收进弹窗。
	configModal string
	// featureModal 是功能中心里打开设置弹框的功能 id（translate / screenshot 等），
	// 空串表示没有弹框；配置不再内联展开，全部收进弹框。
	featureModal                string
	pluginKeywordDraft          string
	featureQuery, featureFilter string
	featureCollapsed            map[string]bool

	// updatesOn 表示更新插件已装配（main 里 mygo.Use 之后才为 true）。
	// 单元测试不跑 main，靠它跳过更新相关的调用。
	updatesOn bool
	// available 是更新插件发现的新版本号，空表示没有可用更新。
	available string

	toastMsg string

	// quitting 表示应用正在退出，窗口的关闭拦截要让路。
	quitting bool

	registered map[string]string

	translationSeq uint64
	// launcher 是复用的快速启动浮窗，首次唤起时创建。
	launcher *launcherSession
	// vscode 保存自定义命令的探测结果，供启动页和项目模式使用。
	vscode vscodeState
	// fork 保存 Fork 的探测结果，没有 CLI 时回退应用本体。
	fork forkState
	// trae 保存 Trae 的命令探测结果。
	trae traeState
}

// refreshMain 让主窗口重绘。后台加载完成后用它同步设置页的状态。
func (a *app) refreshMain() {
	if a.win == nil || a.quitting {
		return
	}
	a.win.Update(func() {})
}

// openSection 打开主窗口并切到指定页面，供启动器的设置类命令使用。
func (a *app) openSection(id string) {
	a.section = id
	a.showMain()
	a.refreshMain()
}

// openConfigModal 打开配置弹窗（目前只有启动器快捷键）。主窗口可能处于
// 隐藏状态（例如从启动器命令的引导跳转过来），必须先把窗口唤起来，
// 否则弹窗没人看得见。
func (a *app) openConfigModal(kind string) {
	a.configModal = kind
	a.section = "overview"
	a.showMain()
	a.refreshMain()
}

// openFeatureModal 打开功能中心里某个功能（划词翻译、截图标注等）的设置
// 弹框并唤起主窗口。翻译浮窗的「打开设置」走这里。
func (a *app) openFeatureModal(id string) {
	a.configModal = ""
	a.featureModal = id
	if pluginID, ok := strings.CutPrefix(id, "plugin-"); ok {
		a.pluginKeywordDraft = a.pluginKeyword(pluginID)
	}
	a.section = "overview"
	a.showMain()
	a.refreshMain()
}

type sectionItem struct {
	id    string
	label string
	icon  string
}

func newApp() *app {
	return &app{
		section:        "overview",
		registered:     map[string]string{},
		localStorePage: storeView{local: true},
	}
}

func (a *app) load() {
	a.loading = true
	defer func() { a.loading = false }()

	cfg := defaultConfig()
	path, err := configPath()
	if err == nil {
		a.configPath = path
		loaded, cerr := loadConfig(path)
		cfg = loaded
		if cerr != nil {
			a.loadErr = cerr.Error()
		}
	} else {
		a.loadErr = err.Error()
	}
	a.settings = cfg.Settings
	a.providers = cfg.Providers
	a.langSel = langLabel(a.settings.TargetLang)
}

func (a *app) persist() error {
	// 加载失败后 UI 仍可使用，但不能把默认值写回损坏或高版本的配置。
	if a.loadErr != "" {
		return fmt.Errorf("配置只读：%s", a.loadErr)
	}
	if a.configPath == "" {
		p, err := configPath()
		if err != nil {
			return err
		}
		a.configPath = p
	}
	// 版本号必须和迁移逻辑保持一致：如果这里仍写 v1，用户关闭搜索源后
	// 下次启动会被 migrateConfig 重新打开。
	a.settings.SchemaVersion = configSchemaVersion
	return saveConfig(a.configPath, Config{
		SchemaVersion: configSchemaVersion,
		Settings:      a.settings,
		Providers:     a.providers,
	})
}

func (a *app) toast(msg string) {
	a.toastMsg = msg
	if a.win == nil {
		return
	}
	time.AfterFunc(2600*time.Millisecond, func() {
		a.win.Update(func() {
			if a.toastMsg == msg {
				a.toastMsg = ""
			}
		})
	})
}

// notify 把提示送到用户当前真正看得见的窗口。主窗口常驻隐藏，
// 光靠 toast 会让启动器里执行的命令失败时毫无反馈。
func (a *app) notify(msg string) {
	if s := a.launcher; s != nil && s.win != nil && !s.closed && s.win.IsVisible() {
		s.notice = msg
		s.fitHeight()
		s.refresh()
		return
	}
	a.toast(msg)
}

// ---------------- 视图根 ----------------

func (a *app) view(c *ui.Context) {
	defer a.usePalette()()

	if a.recording != "" && c.Shortcut(0, ui.KeyEscape) {
		a.stopRecording()
	}
	c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	if !a.sectionVisible(a.section) {
		a.section = "overview"
	}

	ui.Themed(c, a.windowTheme()).Fill().Children(func() {
		ui.Column(c).Fill().Background(colBg).Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
				a.sidebar(c)
				a.content(c)
			})
			if a.toastMsg != "" {
				ui.Row(c).Absolute().LeftPercent(50).Bottom(26).TranslatePercent(-50, 0).
					IgnoreInput(true).Padding(11, 17).Radius(999).Background(colCard).
					Border(1, colLineStrong).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, 0.35)).Children(func() {
					ui.Text(c, a.toastMsg).FontSize(12).TextColor(colText)
				})
			}
			// 弹框都挂在根视图上，后面的画在上层：功能设置弹框可能再打开
			// 供应商编辑弹框，所以它要排在 providerModal 前面。
			a.featureModalView(c)
			a.providerModal(c)
			a.aiSupplierModal(c)
			a.configModalView(c)
			a.logModal(c)
			a.storeConfirmModal(c)
		})
	})
}

// ---------------- 响应式布局 ----------------
// 参考原版 media query：窗口变窄（<980）时侧栏收窄、内边距变小；
// 各网格按可用内容宽度自动降列，窄时堆叠成单列。

func (a *app) winWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	return w
}

func (a *app) compact(c *ui.Context) bool { return a.winWidth(c) < 980 }

func (a *app) sidebarWidth(c *ui.Context) float32 {
	if a.compact(c) {
		return 188
	}
	return 208
}

func (a *app) contentPad(c *ui.Context) float32 {
	if a.compact(c) {
		return 24
	}
	return 32
}

// contentWidth 估算工作区可用宽度（= 窗口宽 - 侧栏 - 左右内边距，封顶 1120）。
func (a *app) contentWidth(c *ui.Context) float32 {
	pad := a.contentPad(c)
	w := min(a.winWidth(c)-a.sidebarWidth(c), 1120) - 2*pad
	if w < 0 {
		w = 0
	}
	return w
}

func (a *app) sidebar(c *ui.Context) {
	ui.Column(c).Width(a.sidebarWidth(c)).Shrink(0).Padding(24, 18, 20, 18).Gap(30).
		Background(colBgElevated).BorderColor(colLine).BorderEndWidth(1).Children(func() {
		// 品牌
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 0, 4, 4).Children(func() {
			if !a.settings.LightTheme || a.icon == nil {
				iconTile(c, "toolbox", 38, 9, colAccent, colPrimaryTxt)
			} else {
				ui.Image(c, a.icon).Size(38, 38)
			}
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, "Toolbox").FontSize(16).Bold()
				ui.Text(c, appSubtitle).FontSize(12).TextColor(colTextMuted)
			})
		})
		// 导航
		ui.Column(c).Gap(6).Children(func() {
			for _, it := range a.visibleSections() {
				a.navItem(c, it)
			}
		})
		ui.Spacer(c)
		ui.Row(c).Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(colLine).AlignItems(ui.Center).Children(func() {
			ghostBtn(c, "v"+appVersion()).Label("查看 Releases").Tooltip("查看 Releases").
				Height(32).Padding(0, 6).Border(0, ui.Transparent).FontSize(12).TextColor(colTextMuted).
				OnClick(func() {
					if err := mygo.Shell.OpenExternal(releasePageURL); err != nil {
						a.toast("打开发布页失败：" + err.Error())
					}
				})
			ui.Spacer(c)
			ghostBtn(c, "检查更新").Tooltip(a.updateHint()).
				Height(32).Padding(0, 6).Border(0, ui.Transparent).FontSize(12).TextColor(colAccentStr).
				OnClick(a.checkUpdate)
		})
	})
}

func (a *app) navItem(c *ui.Context, it sectionItem) {
	active := a.section == it.id
	ic, lc := colTextSoft, colTextSoft
	bg := ui.Transparent
	if active {
		bg, ic, lc = colAccentSoft, colAccentStr, colAccentStr
	}
	b := ui.Button(c.Key("nav-"+it.id), "").Label(it.label).
		Height(42).Radius(11).Padding(0, 12).Justify(ui.Start).Background(bg).Border(0, ui.Transparent)
	b.Children(func() {
		ui.Row(c).Gap(11).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon(it.icon)).FontSize(18).TextColor(ic)
			ui.Text(c, it.label).FontSize(13).TextColor(lc)
		})
		if it.id == "store" && a.storePage.hasUpdates() {
			ui.Image(c, storeNewIcon).Size(35, 15).Absolute().Top(5).Right(8).Label("有插件可更新").IgnoreInput(true)
		}
	})
	if b.Clicked() {
		a.section = it.id
		switch it.id {
		case "store":
			a.loadStore(&a.storePage, storeCached)
		case "local-store":
			a.loadStore(&a.localStorePage, storeCached)
		}
	}
}

func (a *app) content(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		if a.loading {
			ui.Column(c).Fill().Center().Gap(12).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "正在读取本地配置…").FontSize(13).TextColor(colTextMuted)
			})
			return
		}
		ui.Scroll(c.Key("section-" + a.section)).Grow(1).Children(func() {
			ui.Row(c).Justify(ui.Center).Children(func() {
				pad := a.contentPad(c)
				body := ui.Column(c).WidthPercent(100).MaxWidth(1120).Padding(32, pad, 42, pad).Gap(16)
				if a.section == "overview" || a.section == "" {
					body.Padding(20, pad, 16, pad).Gap(12)
				}
				body.Children(func() {
					if a.loadErr != "" {
						ui.Row(c).Gap(9).AlignItems(ui.Center).Padding(13, 16).Radius(12).
							Background(ui.RGBA(255, 107, 104, 0.1)).Children(func() {
							ui.Icon(c, icon("alert")).FontSize(15).TextColor(colDanger)
							ui.Text(c, a.loadErr).FontSize(12).TextColor(colDanger)
						})
					}
					switch a.section {
					case "store":
						a.storeSection(c, &a.storePage)
					case "local-store":
						a.storeSection(c, &a.localStorePage)
					case "commands":
						a.homeCommandsSection(c)
					case "ai":
						a.aiSection(c)
					case "settings":
						a.settingsSection(c)
					default:
						a.overviewSection(c)
					}
				})
			})
		})
	})
}

// ---------------- 功能中心 ----------------

func (a *app) overviewSection(c *ui.Context) {
	hotkey := a.settings.Hotkeys.Launcher
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "功能中心").FontSize(25).Bold()
		ui.Spacer(c)
		if hotkey == "" {
			ui.Text(c, "启动器").FontSize(13).Bold()
		}
		pill(c, a.launcherHotkeyStatus(), colBgSoft, colTextSoft)
		label := "调整"
		if hotkey == "" {
			label = "设置快捷键"
		}
		if secondaryBtn(c, label).Background(colBg).Border(1, colAccentStr).TextColor(colText).Bold().Clicked() {
			a.openConfigModal("launcher-hotkey")
		}
		if hotkey == "" {
			return
		}
		if primaryBtn(c, "打开启动器").Clicked() {
			a.startLauncher()
		}
	})
	if !a.settings.HasCompletedOnboarding {
		a.welcomeCard(c)
	}
	a.homeFeaturesGroup(c)
}

// welcomeCard 只在首次启动时出现，说明主入口已经从主窗口换成了启动器。
func (a *app) welcomeCard(c *ui.Context) {
	ui.Row(c).Gap(20).AlignItems(ui.Center).Padding(22, 24).Radius(17).
		Background(colAccentSoft).Border(1, colLine).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Text(c, "先按一次快捷键试试").FontSize(15).Bold()
			ui.Text(c, "唤起浮窗后输入应用名或文件名回车打开；输入「reindex」等命令词可以执行内置命令。").
				FontSize(12).TextColor(colTextSoft).MaxLines(2)
		})
		if secondaryBtn(c, "知道了").Clicked() {
			a.settings.HasCompletedOnboarding = true
			if err := a.persist(); err != nil {
				a.toast("保存失败：" + err.Error())
			}
			a.refreshMain()
		}
	})
}

// ---------------- 配置弹窗 ----------------

// configModalView 渲染配置弹窗。目前只剩启动器快捷键一种：各功能的设置
// 走 featureModalView 的功能弹框。
func (a *app) configModalView(c *ui.Context) {
	if a.configModal == "" {
		return
	}
	kind := a.configModal
	open := true
	ui.Modal(c, &open, func() {
		if kind == "launcher-hotkey" {
			a.launcherHotkeyModal(c)
		}
	})
	if !open {
		a.stopRecording()
		a.configModal = ""
	}
}

func settingsHeader(c *ui.Context, id, title, closeLabel string) bool {
	clicked := false
	ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(0, 0, 14, 0).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
		featureIcon(c, id)
		ui.Text(c, title).Grow(1).MinWidth(0).MaxLines(1).FontSize(19).Bold()
		b := ghostBtn(c, "").Label(closeLabel).Size(32, 32).Padding(0).Border(0, ui.Transparent).Center()
		b.Children(func() { ui.Icon(c, icon("close")).FontSize(16).TextColor(colTextSoft) })
		clicked = b.Clicked()
	})
	return clicked
}

func settingsRow(c *ui.Context, label string, body func()) {
	ui.Row(c).MinHeight(54).AlignItems(ui.Center).Gap(8).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
		ui.Text(c, label).FontSize(14).Grow(1)
		body()
	})
}

func (a *app) launcherHotkeyModal(c *ui.Context) {
	ui.Column(c).Width(360).Children(func() {
		if settingsHeader(c, "keyboard", "启动器快捷键", "关闭") {
			a.stopRecording()
			a.configModal = ""
		}
		a.hotkeyRecorder(c, "launcher")
		ui.Text(c, "留空时不注册全局快捷键，录制后立即生效。").Margin(12, 0, 0, 0).FontSize(12).TextColor(colTextMuted)
	})
}

func (a *app) providerList(c *ui.Context) {
	ui.Text(c, "翻译服务").FontSize(13).TextColor(colTextMuted).Margin(16, 0, 4, 0)
	for i := range a.providers {
		p := &a.providers[i]
		ui.Row(c.Key("translation-"+p.Kind)).MinHeight(61).Gap(12).AlignItems(ui.Center).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
			ui.Row(c).Size(32, 32).Center().Radius(9).Background(ui.Hex("#f4f4f6")).Children(func() {
				ui.Icon(c, providerIcon(p.Kind)).FontSize(19).TextColor(brandColor(p.Kind))
			})
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, p.Name).FontSize(14).Bold()
				state, proxy := "待配置", "直连"
				if p.Configured {
					state = "已配置"
				}
				if p.UseSystemProxy {
					proxy = "系统代理"
				}
				ui.Text(c, state+"  ·  "+proxy).FontSize(12).TextColor(colTextMuted)
			})
			if ghostBtn(c, "配置").Label(p.Name+"配置").TextColor(colAccentStr).Border(0, ui.Transparent).Clicked() {
				a.openProvider(i)
			}
			if ui.Switch(c, &p.Enabled).Label(p.Name + "启用").Changed() {
				a.afterProviderChange()
			}
		})
	}
}

// ---------------- 设置 ----------------

func (a *app) setLightTheme(light bool) {
	if a.settings.LightTheme == light {
		return
	}
	a.settings.LightTheme = light
	if err := a.persist(); err != nil {
		a.settings.LightTheme = !light
		a.toast("保存外观失败：" + err.Error())
		return
	}
	if a.launcher != nil {
		a.launcher.refresh()
	}
	for _, p := range a.plugins {
		if p.process.Running() {
			a.callPlugin(p, sdk.Command{Action: "theme", Light: light})
		}
	}

}

func behaviorChoice(c *ui.Context, title string, labels [2]string, selected bool, change func(bool)) {
	ui.Row(c.Key(title)).AlignItems(ui.Center).Margin(0, 0, 16, 0).Children(func() {
		ui.Text(c, title).FontSize(13).Grow(1)
		ui.Row(c).Padding(3).Gap(3).Radius(10).Background(colBgSoft).Children(func() {
			for i, label := range labels {
				b := ui.Button(c.Key(label), label).Padding(0, 16).Height(30).Radius(8).Background(ui.Transparent).TextColor(colTextSoft)
				if (i == 1) == selected {
					b.Background(colAccent).TextColor(colPrimaryTxt)
				}
				b.OnClick(func() { change(i == 1) })
			}
		})
	})
}

func (a *app) settingsSection(c *ui.Context) {
	ui.Column(c).Padding(20).Radius(17).Background(colCard).Border(1, colLine).
		Shadow(0, 2, 12, 0, shadowCard).Children(func() {
		ui.Row(c).Gap(13).AlignItems(ui.Center).Margin(0, 0, 18, 0).Children(func() {
			iconTile(c, "settings", 38, 11, colBgSoft, colTextSoft)
			ui.Text(c, "应用行为").FontSize(16).Bold()
		})
		behaviorChoice(c, "外观", [2]string{"深色", "浅色"}, a.settings.LightTheme, a.setLightTheme)
		behaviorChoice(c, "关闭主窗口时", [2]string{"驻留托盘", "退出应用"}, a.settings.QuitOnMainClose, func(quit bool) {
			if a.settings.QuitOnMainClose == quit {
				return
			}
			a.settings.QuitOnMainClose = quit
			if err := a.persist(); err != nil {
				a.settings.QuitOnMainClose = !quit
				a.toast("保存关闭行为失败：" + err.Error())
			}
		})
		ui.Column(c).Gap(16).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Gap(3).Children(func() {
					ui.Text(c, "开机自动启动").FontSize(13)
					ui.Text(c, "登录系统后在托盘常驻").FontSize(11).TextColor(colTextMuted)
				})
				if ui.Switch(c, &a.settings.LaunchAtLogin).Label("开机自动启动").Changed() {
					if err := mygo.App.SetOpenAtLogin(a.settings.LaunchAtLogin); err != nil {
						a.toast("设置开机自启失败：" + err.Error())
					}
					_ = a.persist()
				}
			})
			if devMode {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						ui.Text(c, "本地调试").FontSize(13)
						ui.Text(c, "开启后只显示本地插件入口，关闭后只显示插件商店").FontSize(11).TextColor(colTextMuted)
					})
					on := a.settings.LocalDebug
					if ui.Switch(c, &on).Label("本地调试开关").Changed() {
						a.setLocalDebug(on)
					}
				})
			}
		})
	})

	// 诊断
	ui.Column(c).Padding(20).Radius(17).Background(colCard).Border(1, colLine).
		Shadow(0, 2, 12, 0, shadowCard).Children(func() {
		ui.Row(c).Gap(13).AlignItems(ui.Center).Children(func() {
			iconTile(c, "provider", 38, 11, colBgSoft, colTextSoft)
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "诊断").FontSize(16).Bold()
				ui.Text(c, "查看启动、截图和更新过程中的错误记录。").FontSize(13).TextColor(colTextSoft)
			})
			secondaryBtn(c, "查看日志").OnClick(a.openLog)
		})
	})
}

// ---------------- 部件 ----------------

func (a *app) intro(c *ui.Context, eyebrow, title, desc string, right func()) {
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(5).Children(func() {
			ui.Text(c, eyebrow).FontSize(11).Bold().TextColor(colTextMuted).LetterSpacing(1.4)
			ui.Text(c, title).FontSize(25).Bold().LetterSpacing(-0.8)
			ui.Text(c, desc).FontSize(13).TextColor(colTextSoft)
		})
		if right != nil {
			right()
		}
	})
}

func (a *app) permissionStrip(c *ui.Context, title string, ok bool) {
	settingsRow(c, title, func() {
		if ok {
			ui.Icon(c, icon("check")).FontSize(15).TextColor(colSuccess)
			ui.Text(c, "已授权").FontSize(13).TextColor(colSuccess)
		} else if ghostBtn(c, "前往授权").TextColor(colAccentStr).Clicked() {
			a.onPermission()
		}
	})
}

func (a *app) hotkeyRecorder(c *ui.Context, slot string) {
	recording := a.recording == slot
	acc := a.currentHotkey(slot)
	label := formatHotkey(acc)
	tc := colText
	if recording {
		label = "按下新的组合键…"
		tc = colAccentStr
	}
	settingsRow(c, "快捷键", func() {
		keys := strings.Split(acc, "+")
		if recording || len(keys) == 1 || len(acc) > 20 {
			keys = []string{label}
		} else {
			for i := 0; i < len(keys)-1; i++ {
				keys[i] = strings.TrimSuffix(formatHotkey(keys[i]+"+"), "+")
			}
		}
		for _, key := range keys {
			ui.Row(c).MinWidth(30).Height(30).Padding(0, 8).Radius(7).Center().Background(colCard).Border(1, colLineStrong).Children(func() {
				ui.Text(c, key).FontSize(14).TextColor(tc)
			})
		}
		if recording {
			if secondaryBtn(c, "取消", btnDanger).Clicked() {
				a.stopRecording()
			}
			if acc, ok := captureHotkey(c); ok {
				a.setHotkey(slot, acc)
				// 录制期间全局快捷键是注销状态，这里恢复注册；
				// 录到的新值立即生效，同时落盘，避免重启后回退。
				a.stopRecording()
				switch err := a.persist(); {
				case err != nil:
					a.toast("保存失败：" + err.Error())
				default:
					if other, ok := a.findHotkeyConflict(slot); ok {
						a.toast("提示：该快捷键与「" + other + "」重复，可能相互冲突")
					} else {
						a.toast("快捷键已更新：" + formatHotkey(acc))
					}
				}
			}
		} else {
			if secondaryBtn(c, "录制").MinHeight(32).Clicked() {
				a.startRecording(slot)
			}
			if strings.HasPrefix(slot, "plugin-") && acc != "" && ghostBtn(c, "清除").Clicked() {
				a.setHotkey(slot, "")
				if err := a.persist(); err != nil {
					a.toast("保存失败：" + err.Error())
				} else {
					a.toast("快捷键已清除")
					if a.win != nil {
						a.registerHotkeys()
					}
				}
			}
		}
	})
}

func (a *app) langSelect(c *ui.Context) {
	labels := make([]string, len(targetLangOptions))
	for i, o := range targetLangOptions {
		labels[i] = o.Label
	}
	settingsRow(c, "默认目标语言", func() {
		ui.Select(c, &a.langSel, labels).Width(150).Height(34).Label("默认目标语言")
	})
	if a.settings.TargetLang != langCode(a.langSel) {
		a.settings.TargetLang = langCode(a.langSel)
		// 页面不再提供手动保存按钮，语言切换后立即落盘。
		if err := a.persist(); err != nil {
			a.toast("保存失败：" + err.Error())
		}
	}
}

// iconTile 画一个带圆角底色的图标块。
func iconTile(c *ui.Context, name string, size, radius float32, bg, fg ui.Color) {
	ui.Row(c).Size(size, size).Center().Radius(radius).Background(bg).Children(func() {
		ui.Icon(c, icon(name)).FontSize(size * 0.46).TextColor(fg)
	})
}

func pill(c *ui.Context, text string, bg, fg ui.Color) {
	ui.Row(c).Padding(4, 8).Radius(999).Background(bg).Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(fg)
	})
}

func primaryBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(colAccent).TextColor(colPrimaryTxt).Bold().MinHeight(38).Radius(10).Padding(0, 16)
}

type btnStyle int

const (
	btnConfirm btnStyle = iota
	btnDanger
)

// 在构建时取色，避免按钮预设一直保留启动时的主题。
func secondaryBtn(c *ui.Context, label string, style ...btnStyle) ui.Element {
	bg, fg := colBgSoft, colText
	if len(style) > 0 {
		switch style[0] {
		case btnConfirm:
			bg, fg = colAccent, colPrimaryTxt
		case btnDanger:
			bg, fg = colDanger, colPrimaryTxt
		}
	}
	return ui.Button(c, label).Background(bg).TextColor(fg).Border(1, colLine).MinHeight(38).Radius(10).Padding(0, 16)
}

func ghostBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(ui.Transparent).TextColor(colTextSoft).
		MinHeight(28).Radius(8).Padding(0, 8)
}

// ---------------- 动作 ----------------

func (a *app) visibleSections() []sectionItem {
	items := []sectionItem{{"overview", "功能中心", "home"}}
	if !devMode || !a.settings.LocalDebug {
		items = append(items, sectionItem{"store", "插件商店", "store"})
	}
	if devMode && a.settings.LocalDebug {
		items = append(items, sectionItem{"local-store", "本地插件", "folder"})
	}
	items = append(items,
		sectionItem{"commands", "内置命令", "code"},
		sectionItem{"ai", "AI供应商", "provider"},
		sectionItem{"settings", "设置", "settings"},
	)
	return items
}

func (a *app) sectionVisible(id string) bool {
	for _, it := range a.visibleSections() {
		if it.id == id {
			return true
		}
	}
	return false
}

func (a *app) currentHotkey(slot string) string {
	if id, ok := strings.CutPrefix(slot, "plugin-"); ok {
		return a.pluginHotkey(id)
	}
	switch slot {
	case "translate":
		return a.settings.Hotkeys.Translate
	case "screenshot":
		return a.settings.Hotkeys.Screenshot
	case "launcher":
		return a.settings.Hotkeys.Launcher
	}
	return ""
}

func (a *app) setHotkey(slot, acc string) {
	if id, ok := strings.CutPrefix(slot, "plugin-"); ok {
		if a.settings.PluginHotkeys == nil {
			a.settings.PluginHotkeys = map[string]string{}
		}
		if p := a.plugins[id]; acc != "" && p != nil && strings.EqualFold(acc, p.manifest.Hotkey) {
			delete(a.settings.PluginHotkeys, id)
			return
		}
		a.settings.PluginHotkeys[id] = acc
		return
	}
	switch slot {
	case "translate":
		a.settings.Hotkeys.Translate = acc
	case "screenshot":
		a.settings.Hotkeys.Screenshot = acc
	case "launcher":
		a.settings.Hotkeys.Launcher = acc
	}
}

// findHotkeyConflict 找出与 slot 新快捷键重复的其他插件。空值不参与比较，
// 否则两个都未设置的插件会被误报冲突。
func (a *app) findHotkeyConflict(slot string) (string, bool) {
	acc := a.currentHotkey(slot)
	if acc == "" {
		return "", false
	}
	others := []struct{ slot, label string }{
		{"translate", "划词翻译"},
		{"screenshot", "截图标注"},
		{"launcher", "启动器"},
	}
	ids := make([]string, 0, len(a.plugins))
	for id := range a.plugins {
		if id == "translate" || id == "screenshot" {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		label := id
		if p := a.plugins[id]; p != nil && p.manifest.Name != "" {
			label = p.manifest.Name
		}
		others = append(others, struct{ slot, label string }{"plugin-" + id, label})
	}
	for _, o := range others {
		if o.slot == slot {
			continue
		}
		other := a.currentHotkey(o.slot)
		if other != "" && strings.EqualFold(other, acc) {
			return o.label, true
		}
	}
	return "", false
}

func (a *app) afterFeatureChange(kind string) {
	if !a.sectionVisible(a.section) {
		a.section = "overview"
	}
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	a.registerHotkeys()
	label, on := a.featureMeta(kind)
	if kind == "translate" && !on {
		a.translationSeq++
		a.hideTool(kind)
	}
	switch {
	case on:
		a.toast(label + " 已开启")
	default:
		a.toast(label + " 已关闭，快捷键一并注销")
	}
}

func (a *app) featureMeta(kind string) (string, bool) {
	switch kind {
	case "translate":
		return "划词翻译", a.settings.TranslationEnabled
	case "screenshot":
		return "截图标注", a.settings.ScreenshotEnabled
	}
	return "", false
}

func (a *app) afterProviderChange() {
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
	}
}

// checkUpdate 打开更新窗口。真正的检查、下载、签名校验与替换都由
// mygo 的更新插件完成（updater/native），这里只负责发起。
func (a *app) checkUpdate() {
	if !a.updatesOn {
		a.notify("开发构建不检查更新，请使用打包后的 App")
		return
	}
	updater.CheckForUpdates()
}

func (a *app) updateHint() string {
	if !a.updatesOn {
		return "开发构建不检查更新"
	}
	if a.available != "" {
		return "发现新版本 v" + a.available
	}
	if t := updater.LastCheck(); !t.IsZero() {
		return "上次检查 " + t.Local().Format("01-02 15:04")
	}
	return "尚未检查更新"
}

// refreshUpdateState 同步插件发现的新版本，并让界面重绘。
func (a *app) refreshUpdateState() {
	if !a.updatesOn {
		return
	}
	a.available = updater.AvailableVersion()
	if a.win != nil {
		a.win.Update(func() {})
	}
}

// triggerPlugin 通过全局快捷键唤起插件；原生工具沿用各自入口。
func (a *app) triggerPlugin(id string) {
	switch id {
	case "translate":
		a.startTranslation()
		return
	case "screenshot":
		a.startCapture()
		return
	case "image-compress":
		a.showImageCompressor()
		return
	}
	p := a.plugins[id]
	if p == nil {
		return
	}
	a.openPlugin(p, nil)
}

func (a *app) registerHotkeys() {
	// 录制期间快捷键是刻意注销的；功能开关等路径也会走到这里，
	// 不能把刚注销的组合键又注册回去。
	if a.recording != "" {
		return
	}
	var failed []string
	expected := map[string]bool{}
	register := func(slot string, enabled bool, acc string, fn func()) {
		expected[slot] = true
		if err := a.ensureHotkey(slot, enabled, acc, fn); err != nil {
			failed = append(failed, acc)
		}
	}
	register("translate", a.plugins["translate"] != nil && a.settings.TranslationEnabled, a.settings.Hotkeys.Translate, a.startTranslation)
	register("screenshot", a.plugins["screenshot"] != nil && a.settings.ScreenshotEnabled, a.settings.Hotkeys.Screenshot, a.startCapture)
	// 启动器没有开关：它是主入口，快捷键始终注册。
	register("launcher", true, a.settings.Hotkeys.Launcher, a.startLauncher)
	ids := make([]string, 0, len(a.plugins))
	for id := range a.plugins {
		if id == "translate" || id == "screenshot" {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if a.plugins[id] == nil {
			continue
		}
		pluginID := id
		register("plugin-"+id, a.pluginEnabled(id), a.pluginHotkey(id), func() { a.triggerPlugin(pluginID) })
	}
	// 卸载或热重载后，已不存在的插件槽位要注销掉。
	for slot, old := range a.registered {
		if expected[slot] {
			continue
		}
		mygo.GlobalShortcut.Unregister(old)
		delete(a.registered, slot)
	}
	if len(failed) > 0 {
		// 注册失败以前只写日志，用户会以为功能坏了。
		a.toast("快捷键注册失败：" + strings.Join(failed, "、") + "，可能已被其他程序占用")
	}
	a.refreshTrayShortcuts()
}

func (a *app) ensureHotkey(slot string, enabled bool, acc string, fn func()) error {
	if old, ok := a.registered[slot]; ok {
		mygo.GlobalShortcut.Unregister(old)
		delete(a.registered, slot)
	}
	if !enabled || acc == "" {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(acc, fn); err != nil {
		log.Printf("注册快捷键 %s 失败：%v", acc, err)
		return err
	}
	a.registered[slot] = acc
	return nil
}

// unregisterHotkeys 注销当前所有全局快捷键。
func (a *app) unregisterHotkeys() {
	for slot, acc := range a.registered {
		mygo.GlobalShortcut.Unregister(acc)
		delete(a.registered, slot)
	}
}

// startRecording 进入快捷键录制。
// 录制期间必须先注销全局快捷键，否则按下当前生效的组合键（如 F1）会被
// 全局快捷键截走，根本录不进来。
func (a *app) startRecording(slot string) {
	if a.recording == slot {
		return
	}
	a.unregisterHotkeys()
	a.recording = slot
}

// stopRecording 结束录制并恢复全局快捷键注册。
func (a *app) stopRecording() {
	if a.recording == "" {
		return
	}
	a.recording = ""
	a.registerHotkeys()
}
