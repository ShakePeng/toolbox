package main

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
	"toolbox/internal/plugin"
)

type devPlugin struct {
	manifest sdk.Manifest
	process  plugin.Process
	ctx      context.Context
	stop     context.CancelFunc
	lastArgs []string
	pending  int
	icon     *ui.SVG
}

func (a *app) watchDevPlugins() {
	if a.configPath == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopPlugins = cancel
	a.storePage.ctx = ctx
	a.localStorePage.ctx = ctx
	a.initStore()
	if devMode && a.settings.LocalDebug {
		a.startDevWatch()
	}
}

// startDevWatch 启动 dev-plugins 监听，仅在开发模式且本地调试开启时运行。
func (a *app) startDevWatch() {
	if a.devWatchStop != nil || a.localStorePage.ctx == nil || a.configPath == "" {
		return
	}
	ctx, cancel := context.WithCancel(a.localStorePage.ctx)
	a.devWatchStop = cancel
	dir := filepath.Join(filepath.Dir(a.configPath), "dev-plugins")
	go func() {
		err := plugin.WatchDev(ctx, dir, func(list []sdk.Manifest) {
			a.win.Update(func() {
				if !a.quitting && a.devWatchStop != nil {
					a.devManifests = list
					a.syncPlugins()
				}
			})
		})
		if err != nil {
			log.Printf("启动开发插件监听：%v", err)
		}
	}()
}

// stopDevWatch 停止 dev-plugins 监听并卸下热重载插件。
func (a *app) stopDevWatch() {
	if a.devWatchStop != nil {
		a.devWatchStop()
		a.devWatchStop = nil
	}
	a.devManifests = nil
}

// devWatchActive 报告开发插件监听是否处于开启状态。
func (a *app) devWatchActive() bool {
	return a.devWatchStop != nil
}

// 主线程替换命令表。仅重载发生变化的插件，未调用的插件不启动。
func (a *app) applyPlugins(ctx context.Context, list []sdk.Manifest) {
	old := a.plugins
	a.plugins = make(map[string]*devPlugin)
	a.pluginCommands = nil
	changed := false
	for _, m := range list {
		keyword := pluginKeywordFor(a.settings, m)
		custom := a.custom.items[m.ID]
		isCustom := custom.Dir != "" && m.Entry == custom.Runtime().Entry
		// 自定义插件允许同名，冲突时只注册用户选择的触发词。
		conflict := a.imageCompressCommandConflict(keyword) != "" || strings.EqualFold(keyword, a.imageCompressCommand()) || !isCustom && a.isBuiltinCommand(m.Name)
		if a.plugins[m.ID] != nil || (m.Type == "" && !nativeTool(m.ID) && conflict) {
			log.Printf("开发插件 %s 标识或触发词冲突", m.ID)
			continue
		}
		p := old[m.ID]
		if p == nil || !reflect.DeepEqual(p.manifest, m) {
			child, stop := context.WithCancel(ctx)
			p = &devPlugin{manifest: m, process: plugin.Process{ID: m.ID, Path: m.Entry, Development: strings.HasSuffix(filepath.Dir(m.Entry), "dev-plugins")}, ctx: child, stop: stop}
			if a.logs != nil {
				p.process.DebugLog = devMode
				p.process.TemporaryDebug = a.logs.debugging
				temporary := !devMode && !p.process.Development
				p.process.NewStderr = func() io.WriteCloser { return &pluginLogWriter{store: a.logs, id: m.ID, temporary: temporary} }
			}
			p.icon = parsePluginIcon(m.IconSVG)
			log.Printf("注册插件 %s，触发词 %s", m.ID, keyword)
			changed = true
		}
		a.plugins[m.ID] = p
		if m.Type != "" || nativeTool(m.ID) {
			continue
		}
		names := []string{keyword, strings.ReplaceAll(m.Name, " ", "")}
		if isCustom && (a.imageCompressCommandConflict(names[1]) != "" || strings.EqualFold(names[1], a.imageCompressCommand())) {
			names = names[:1]
		}
		a.pluginCommands = append(a.pluginCommands, builtinCommand{
			ID: builtinCommandID("plugin-" + m.ID), AcceptsText: m.AcceptsText, Names: names, Title: m.Name, Desc: m.Description, Icon: "launcher", Tool: "plugin-" + m.ID,
			Run: func(s *launcherSession, arg string) error {
				if p.manifest.SelectionCount > 0 && s.summonedFromFileManager {
					a.openSelectionPlugin(p, s.fileManagerWindow)
				} else {
					a.openPlugin(p, []string{arg})
				}
				return nil
			},
		})
	}
	for id, prev := range old {
		if next := a.plugins[id]; next != prev {
			changed = true
			running := prev.process.Running()
			prev.stop()
			go prev.process.Close()
			if next != nil && running && !nativeTool(id) && a.custom.items[id].Dir == "" {
				a.openPlugin(next, prev.lastArgs)
			}
		}
	}
	if a.featureModal != "" {
		id := a.featureModal
		if pluginID, ok := strings.CutPrefix(id, "plugin-"); ok {
			if a.plugins[pluginID] == nil {
				a.featureModal = ""
			}
		}
		if id == "websearch" {
			id = "web-search"
		}
		if old[id] != nil && a.plugins[id] == nil {
			a.featureModal = ""
		}
	}
	if a.win != nil {
		if changed || old["translate"] != a.plugins["translate"] || old["image-compress"] != a.plugins["image-compress"] {
			a.registerHotkeys()
			a.refreshTrayShortcuts()
		}
		if old["vscode"] != a.plugins["vscode"] {
			a.detectVSCodeCommand()
		}
		if old["trae"] != a.plugins["trae"] {
			a.detectTraeCommand()
		}
		if old["fork"] != a.plugins["fork"] {
			a.detectForkCommand()
		}
	}
	if a.launcher != nil {
		a.launcher.projectSettingsChanged()
	}
}

func (a *app) openSelectionPlugin(p *devPlugin, handle uintptr) {
	go func() {
		paths, err := fetchFileManagerSelection(handle)
		a.win.Update(func() {
			if a.quitting || a.plugins[p.manifest.ID] != p {
				return
			}
			if err != nil {
				a.notify("读取文件管理器选区失败：" + err.Error())
			}
			if err != nil || len(paths) != p.manifest.SelectionCount {
				paths = nil
			}
			a.openPlugin(p, paths)
		})
	}()
}

func (a *app) openPlugin(p *devPlugin, args []string) {
	if a.storeBusy == p.manifest.ID {
		return
	}
	if p.manifest.Type != "" || nativeTool(p.manifest.ID) {
		id := p.manifest.ID
		if id == "web-search" {
			id = "websearch"
		}
		a.openFeatureModal(id)
		return
	}
	p.lastArgs = args
	a.callPlugin(p, sdk.Command{Action: "open", Light: a.settings.LightTheme, Args: args})
}

func (a *app) callPlugin(p *devPlugin, cmd sdk.Command) {
	if a.storeBusy == p.manifest.ID && a.isCustom(p.manifest.ID) {
		return
	}
	p.pending++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		_, err := p.process.Call(ctx, cmd)
		a.win.Update(func() {
			p.pending--
			if a.plugins[p.manifest.ID] != p || p.ctx.Err() != nil {
				return
			}
			if a.isCustom(p.manifest.ID) {
				delete(a.custom.failures, p.manifest.ID)
				if err != nil {
					if a.custom.failures == nil {
						a.custom.failures = map[string]string{}
					}
					a.custom.failures[p.manifest.ID] = err.Error()
					a.notify(p.manifest.Name + " 调用失败：" + err.Error())
				}
			} else if err != nil {
				a.notify(p.manifest.Name + "调用失败")
			}
		})
	}()
}

func (a *app) configPlugin(id string) *devPlugin {
	if p := a.plugins[id]; p != nil && p.manifest.Type != "" {
		return p
	}
	return nil
}

// pluginEnabled 判断插件是否启用。有专用设置字段的插件读该字段，
// 其余插件（如第三方插件）读 PluginEnabled，缺省启用。
func (a *app) pluginEnabled(id string) bool {
	if sw := a.pluginSwitch(id); sw != nil {
		return *sw
	}
	if on, ok := a.settings.PluginEnabled[id]; ok {
		return on
	}
	return true
}

// setPluginEnabled 写入通用插件开关并保存；启用时删除记录保持配置精简。
func (a *app) setPluginEnabled(id string, on bool) {
	if on {
		delete(a.settings.PluginEnabled, id)
	} else {
		if a.settings.PluginEnabled == nil {
			a.settings.PluginEnabled = map[string]bool{}
		}
		a.settings.PluginEnabled[id] = false
	}
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
	}
	if a.win != nil && a.recording == "" {
		a.registerHotkeys()
	}
}

// pluginKeywordFor 返回配置覆盖后的触发词，未覆盖时沿用清单里的 Keyword。
func pluginKeywordFor(s Settings, m sdk.Manifest) string {
	if kw := strings.TrimSpace(s.PluginKeywords[m.ID]); kw != "" {
		return kw
	}
	return m.Keyword
}

// pluginKeyword 返回插件当前生效的启动器触发词。
func (a *app) pluginKeyword(id string) string {
	if kw := strings.TrimSpace(a.settings.PluginKeywords[id]); kw != "" {
		return kw
	}
	if p := a.plugins[id]; p != nil {
		return p.manifest.Keyword
	}
	return ""
}

// pluginHotkey 返回插件当前生效的全局快捷键；空串表示没有。
// PluginHotkeys 里存在空值表示用户主动清除了清单自带的快捷键。
func (a *app) pluginHotkey(id string) string {
	if acc, ok := a.settings.PluginHotkeys[id]; ok {
		return strings.TrimSpace(acc)
	}
	if p := a.plugins[id]; p != nil {
		return strings.TrimSpace(p.manifest.Hotkey)
	}
	return ""
}

// pluginKeywordConflict 校验插件触发词是否与内置命令、其他插件、快速打开
// 或搜索引擎触发词重名；返回空串表示可用。
func (a *app) pluginKeywordConflict(id, keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if utf8.RuneCountInString(keyword) < 2 || strings.IndexFunc(keyword, unicode.IsSpace) >= 0 {
		return "触发词至少两个字符且不能包含空白"
	}
	for _, cmd := range builtinCommandTable() {
		for _, name := range cmd.Names {
			if strings.EqualFold(name, keyword) {
				return "“" + keyword + "”是内置命令，不能作为插件触发词"
			}
		}
	}
	for _, cmd := range a.pluginCommands {
		if string(cmd.ID) == "plugin-"+id {
			continue
		}
		for _, name := range cmd.Names {
			if strings.EqualFold(name, keyword) {
				return "“" + keyword + "”已被其他插件占用"
			}
		}
	}
	for _, reserved := range []string{a.imageCompressCommand(), a.vscodeCommand(), a.traeCommand(), a.forkCommand()} {
		if strings.EqualFold(keyword, reserved) {
			return "“" + keyword + "”已被其他功能触发词占用"
		}
	}
	for _, eng := range a.settings.LauncherWebSearchEngines {
		if strings.EqualFold(strings.TrimSpace(eng.Command), keyword) {
			return "“" + keyword + "”已被网页搜索触发词占用"
		}
	}
	return ""
}

// setPluginKeyword 保存插件的触发词覆盖并重建命令表；空串恢复清单默认值。
func (a *app) setPluginKeyword(id, keyword string) bool {
	p := a.plugins[id]
	if p == nil {
		return false
	}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		keyword = p.manifest.Keyword
	}
	if keyword == a.pluginKeyword(id) {
		return true
	}
	if reason := a.pluginKeywordConflict(id, keyword); reason != "" {
		a.toast(reason)
		a.pluginKeywordDraft = a.pluginKeyword(id)
		return false
	}
	if keyword == p.manifest.Keyword {
		delete(a.settings.PluginKeywords, id)
	} else {
		if a.settings.PluginKeywords == nil {
			a.settings.PluginKeywords = map[string]string{}
		}
		a.settings.PluginKeywords[id] = keyword
	}
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return false
	}
	a.pluginKeywordDraft = keyword
	a.syncPlugins()
	a.toast("触发词已更新：" + keyword)
	return true
}

func (a *app) pluginSwitch(id string) *bool {
	switch id {
	case "translate":
		return &a.settings.TranslationEnabled
	case "image-compress":
		return &a.settings.ImageCompress.Enabled
	case "screenshot":
		return &a.settings.ScreenshotEnabled
	case "vscode":
		return &a.settings.LauncherVSCodeEnabled
	case "trae":
		return &a.settings.LauncherTraeEnabled
	case "fork":
		return &a.settings.LauncherForkEnabled
	case "web-search":
		return &a.settings.LauncherWebSearchEnabled
	}
	return nil
}
