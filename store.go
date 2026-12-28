package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/ShakePeng/toolbox-plugins/sdk"
	"github.com/egoist/mygo"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"toolbox/internal/store"
)

const storePlatform = runtime.GOOS + "-" + runtime.GOARCH

func parsePluginIcon(data string) *ui.SVG {
	if data == "" || len(data) > 32768 {
		return nil
	}
	svg, err := ui.ParseSVG([]byte(data))
	if err != nil {
		log.Printf("解析插件图标：%v", err)
		return nil
	}
	return svg
}
func pluginIcon(c *ui.Context, svg *ui.SVG, size float32) {
	if svg != nil {
		ui.Image(c, svg).Size(size, size)
	} else {
		iconTile(c, "app", size, 8, colAccentSoft, colAccentStr)
	}
}

// storeView 是一个商店页面的状态。线上商店与本地插件商店各持一份，
// 索引、安装目录和已安装状态互不共享。
type storeView struct {
	icons         map[string]*ui.SVG
	ctx           context.Context
	manager       store.Manager
	installed     map[string]store.State
	ready         bool
	catalog       store.Catalog
	query         string
	installedOnly bool
	request       int
	failed        bool
	refreshing    bool
	local         bool
}

func (v *storeView) key() string {
	if v.local {
		return "local-store"
	}
	return "store"
}

func (a *app) initStore() {
	host, _, _ := strings.Cut(appVersion(), "-")
	base := filepath.Dir(a.configPath)
	// 线上商店在开发版也允许联网下载；本地商店只读本机候选包。
	online := store.Manager{Dir: filepath.Join(base, "store"), Host: host, Platform: storePlatform}
	local := store.Manager{Dir: filepath.Join(base, "local-store"), Host: host, Platform: storePlatform, Local: true}
	a.storePage.manager = online
	a.storePage.local = false
	a.localStorePage.manager = local
	a.localStorePage.local = true
	localDebug := devMode && a.settings.LocalDebug
	go func() {
		states, err := online.Load()
		if err != nil {
			log.Printf("恢复商店插件：%v", err)
		}
		var localStates map[string]store.State
		if localDebug {
			if localStates, err = local.Load(); err != nil {
				log.Printf("恢复本地插件：%v", err)
			}
		}
		a.win.Update(func() {
			if a.quitting {
				return
			}
			a.storePage.installed = states
			a.storePage.ready = true
			if localDebug {
				a.localStorePage.installed = localStates
				a.localStorePage.ready = true
			}
			a.syncPlugins()
			a.resumeUpgrade(false)
		})
	}()
}

// syncPlugins 按 dev-plugins > local-store > store 的优先级合并插件，同 ID 只注册一份。
func (a *app) syncPlugins() {
	var list []sdk.Manifest
	if devMode && a.settings.LocalDebug {
		list = slices.Clone(a.devManifests)
	}
	seen := make(map[string]bool, len(list))
	for _, m := range list {
		seen[m.ID] = true
	}
	views := []*storeView{&a.storePage}
	if devMode && a.settings.LocalDebug {
		views = append([]*storeView{&a.localStorePage}, views...)
	}
	for _, view := range views {
		for id, state := range view.installed {
			if seen[id] {
				continue
			}
			seen[id] = true
			list = append(list, view.manager.Manifest(state.Current))
		}
	}
	slices.SortStableFunc(list[len(a.devManifests):], func(a, b sdk.Manifest) int { return strings.Compare(a.ID, b.ID) })
	a.applyPlugins(a.storePage.ctx, list)
}

func (a *app) changePlugin(view *storeView, item store.Plugin, remove bool) {
	if a.storeBusy != "" || !view.ready {
		return
	}
	id := item.ID
	old := view.installed[id]
	p := a.plugins[id]
	if p != nil && p.process.Running() && !nativeTool(id) {
		a.notify("请先关闭" + item.Name)
		return
	}
	if !remove && !nativeTool(id) && item.Type == "" && a.plugins[id] == nil && (a.imageCompressCommandConflict(item.Keyword) != "" || strings.EqualFold(item.Keyword, a.imageCompressCommand()) || a.isBuiltinCommand(item.Name)) {
		a.notify("插件触发词已被占用")
		return
	}
	a.storeBusy = id
	manager, ctx := view.manager, view.ctx
	go func() {
		next := old
		var err error
		// 常驻窗口关闭后进程仍在。先确认没有任务、蒙层或贴图，再释放包文件。
		if nativeTool(id) && p != nil && p.process.Running() {
			check, cancel := context.WithTimeout(ctx, 4*time.Second)
			status, e := p.process.Call(check, sdk.Command{Action: "status"})
			cancel()
			if e != nil {
				err = e
			} else if status.Visible || status.Busy {
				err = errors.New("请先结束任务并关闭插件窗口和贴图")
			} else {
				p.process.Close()
			}
		}
		if err == nil && remove {
			choice, e := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageWarning, Title: "卸载插件", Message: "确定卸载「" + old.Current.Name + "」吗？", Buttons: []string{"取消", "卸载"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}})
			err = e
			if err == nil && choice.Button == 1 {
				err = manager.Remove(old.Current)
				if err == nil {
					next = store.State{}
				}
			}
		} else if err == nil {
			next, err = manager.Install(ctx, item, old)
		}
		a.win.Update(func() {
			a.storeBusy = ""
			if a.quitting {
				return
			}
			if next.Current.Version != old.Current.Version {
				if next.Current.ID == "" {
					delete(view.installed, id)
				} else {
					view.installed[id] = next
					if view == &a.storePage {
						a.recordRestored()
					}
				}
				a.syncPlugins()
			}
			if err != nil {
				log.Printf("插件 %s 操作失败：%v", id, err)
				a.notify("插件操作失败：" + err.Error())
			}
		})
	}()
}

func (a *app) loadStore(view *storeView, refresh bool) {
	if a.win == nil || a.configPath == "" {
		return
	}
	view.request++
	request := view.request
	path := filepath.Join(view.manager.Dir, "index.json")
	manager, ctx := view.manager, view.ctx
	onlineRefresh := refresh && !manager.Local
	if onlineRefresh {
		view.refreshing = true
	}
	go func() {
		var catalog store.Catalog
		var err error
		// 本地商店只读磁盘上的候选索引；线上商店的刷新才联网。
		if refresh && !manager.Local {
			catalog, err = manager.Refresh(ctx)
		} else {
			f, e := os.Open(path)
			err = e
			if err == nil {
				defer f.Close()
				catalog, err = store.Read(f)
			} else if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			log.Printf("读取插件索引失败：%v", err)
		}
		a.win.Update(func() {
			if request != view.request {
				return
			}
			view.refreshing = false
			view.failed = err != nil
			if err == nil {
				view.catalog = catalog
				view.icons = map[string]*ui.SVG{}
				for _, item := range catalog.Plugins {
					view.icons[item.ID] = parsePluginIcon(item.IconSVG)
				}
			}
			if onlineRefresh {
				if err != nil {
					a.notify("刷新插件索引失败：" + err.Error())
				} else {
					a.notify("插件索引已更新")
				}
			}
		})
	}()
}

func (a *app) storeItems(view *storeView) ([]store.Plugin, int) {
	catalog := view.catalog
	catalog.Plugins = slices.Clone(catalog.Plugins)
	for id, state := range view.installed {
		if !slices.ContainsFunc(catalog.Plugins, func(item store.Plugin) bool { return item.ID == id }) {
			catalog.Plugins = append(catalog.Plugins, state.Current)
		}
	}
	items := catalog.Search(view.query, storePlatform)
	slices.SortFunc(items, func(a, b store.Plugin) int { return strings.Compare(a.ID, b.ID) })
	installed := 0
	for _, item := range items {
		if state, ok := view.installed[item.ID]; ok && state.Current.ID != "" {
			installed++
		}
	}
	return items, installed
}

// devPluginsBlock 在本地插件页只读展示热重载中的 dev-plugins，不参与安装操作。
func (a *app) devPluginsBlock(c *ui.Context) {
	if len(a.devManifests) == 0 {
		return
	}
	ui.Column(c).Gap(8).Padding(16).Radius(14).Background(colCard).Border(1, colLine).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "热重载中").FontSize(14).Bold()
			ui.Text(c, fmt.Sprintf("%d 个", len(a.devManifests))).FontSize(12).TextColor(colTextMuted)
			ui.Spacer(c)
			ui.Text(c, "来自 dev-plugins，仅开发版监听").FontSize(12).TextColor(colTextMuted)
		})
		for _, m := range a.devManifests {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				pill(c, "热重载", colAccentSoft, colAccentStr)
				ui.Text(c, m.Name).FontSize(13).Bold()
				ui.Text(c, m.ID).FontSize(12).TextColor(colTextMuted)
				if m.Keyword != "" && m.Type == "" {
					pill(c, m.Keyword, colBgSoft, colTextSoft)
				}
			})
		}
	})
}

func (a *app) storeSection(c *ui.Context, view *storeView) {
	title := "插件商店"
	if view.local {
		title = "本地插件"
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(25).Bold()
		ui.Spacer(c)
		if view.refreshing {
			ui.Spinner(c)
		}
		refreshLabel := "刷新"
		if view.refreshing {
			refreshLabel = "刷新中…"
		}
		if ghostBtn(c, refreshLabel).Disabled(view.refreshing || a.storeBusy == upgradeBusy).Label("刷新插件索引").Height(32).Clicked() {
			a.loadStore(view, true)
		}
		ui.Box(c).Width(12)
		ui.TextInput(c.Key(view.key()+"-search"), &view.query).Label("搜索插件").Placeholder("搜索插件名称、ID 或触发词").Width(248).Height(34)
	})
	if view.local {
		ui.Text(c, "只读取本机插件包，不访问网络。导入：go run ./cmd/store-preview ../toolbox-plugins/.dev/packages/*/v0.1.0/index.json").FontSize(12).TextColor(colTextMuted)
		a.devPluginsBlock(c)
	}
	items, installed := a.storeItems(view)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		for i, label := range []string{"全部", "已安装"} {
			n := len(items)
			if i == 1 {
				n = installed
			}
			b := ui.Button(c.Key(view.key()+"-"+label), fmt.Sprintf("%s  %d", label, n)).Label(label).Height(32).Padding(0, 12).Radius(8).Border(0, ui.Transparent).Background(ui.Transparent).TextColor(colTextSoft)
			if view.installedOnly == (i == 1) {
				b.Background(colAccentSoft).TextColor(colAccentStr).Bold()
			}
			if b.Clicked() {
				view.installedOnly = i == 1
			}
		}
	})
	if !view.local && len(a.settings.PendingPlugins) > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			msg := fmt.Sprintf("2.x 升级 · 还有 %d 个插件待恢复", len(a.settings.PendingPlugins))
			if a.storeBusy == upgradeBusy {
				msg = "正在恢复 2.x 插件…"
			}
			ui.Text(c, msg).FontSize(13).TextColor(colTextSoft)
			if ghostBtn(c, "重试恢复").Disabled(a.storeBusy != "" || !view.ready).Clicked() {
				a.resumeUpgrade(true)
			}
		})
	}
	if view.failed {
		failed := "读取插件索引失败"
		if view.local {
			failed = "读取本地索引失败"
		}
		ui.Text(c, failed).FontSize(13).TextColor(colDanger)
	}
	if view.installedOnly {
		items = slices.DeleteFunc(items, func(p store.Plugin) bool {
			state, ok := view.installed[p.ID]
			return !ok || state.Current.ID == ""
		})
	}
	if len(items) == 0 {
		label := "暂无插件"
		if view.local {
			label = "还没有导入本地插件包"
		}
		if strings.TrimSpace(view.query) != "" {
			label = "没有匹配的插件"
		} else if view.installedOnly {
			label = "暂无已安装的插件"
		}
		ui.Column(c).Height(180).Center().Gap(12).Children(func() {
			ui.Icon(c, icon("store")).FontSize(32).TextColor(colTextMuted)
			ui.Text(c, label).FontSize(14).TextColor(colTextMuted)
		})
		return
	}
	cols := 2
	if a.contentWidth(c) >= 1000 {
		cols = 3
	}
	for row := range slices.Chunk(items, cols) {
		ui.Row(c).Gap(16).Children(func() {
			for _, item := range row {
				a.storeCard(c, view, item)
			}
			for i := len(row); i < cols; i++ {
				ui.Box(c).Grow(1).Basis(0)
			}
		})
	}
}

// activeSource 说明当前生效插件来自哪里，供卡片标注被覆盖时的实际来源。
func (a *app) activeSource(p *devPlugin) string {
	if p.process.Development {
		return "热重载生效中"
	}
	for _, v := range []*storeView{&a.localStorePage, &a.storePage} {
		if state, ok := v.installed[p.manifest.ID]; ok && v.manager.Manifest(state.Current).Entry == p.manifest.Entry {
			if v.local {
				return "本地安装版生效中"
			}
			return "商店安装版生效中"
		}
	}
	return ""
}

func (a *app) storeCard(c *ui.Context, view *storeView, item store.Plugin) {
	p := a.plugins[item.ID]
	installed := view.installed[item.ID].Current
	has := installed.ID != ""
	active := p != nil && (!has || p.manifest.Entry != view.manager.Manifest(installed).Entry)
	update := has && store.Newer(item.Version, installed.Version)
	ui.Column(c.Key(view.key()+"-card-"+item.ID)).Grow(1).Basis(0).MinWidth(0).Padding(20).Gap(16).Radius(16).Background(colCard).Border(1, colLine).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if item.Type != "" {
				id := item.ID
				if id == "web-search" {
					id = "websearch"
				}
				featureIcon(c, id)
			} else if p != nil {
				pluginIcon(c, p.icon, 32)
			} else {
				pluginIcon(c, view.icons[item.ID], 32)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, item.Name).FontSize(16).Bold().MaxLines(1)
				ui.Text(c, item.ID).FontSize(12).TextColor(colTextMuted).MaxLines(1)
			})
			if has {
				pill(c, "已安装", colAccentSoft, colAccentStr)
			} else {
				pill(c, "未安装", colBgSoft, colTextMuted)
			}
		})
		meta := "本地开发版"
		if item.Version != "" {
			size := item.Assets[storePlatform].Size
			prefix := "可安装"
			if size < 1000 {
				meta = fmt.Sprintf("%s v%s  ·  %d B", prefix, item.Version, size)
			} else {
				meta = fmt.Sprintf("%s v%s  ·  %.1f MB", prefix, item.Version, float64(size)/1e6)
			}
		}
		if has {
			meta = "已安装 v" + installed.Version
			if update {
				meta += "  →  v" + item.Version
			}
		}
		if active || p != nil && p.process.Development {
			if note := a.activeSource(p); note != "" {
				meta += "  ·  " + note
			}
		}
		ui.Text(c, meta).FontSize(13).TextColor(colTextSoft)
		// 权限来自索引里的清单，安装前就能看到插件需要哪些系统能力。
		if labels := permissionLabels(item.Permissions); labels != "" {
			ui.Text(c, "权限："+labels).FontSize(12).TextColor(colTextMuted).MaxLines(1)
		}
		ui.Box(c).Height(1).Background(colLine)
		ui.Row(c).Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
			if item.ID != "translate" && item.ID != "screenshot" && item.Keyword != "" {
				ui.Text(c, "触发词").FontSize(12).TextColor(colTextMuted)
				pill(c, item.Keyword, colBgSoft, colTextSoft)
			}
			if item.Hotkey != "" {
				ui.Text(c, "快捷键").FontSize(12).TextColor(colTextMuted)
				pill(c, formatHotkey(item.Hotkey), colBgSoft, colTextSoft)
			}
			ui.Spacer(c)
			if a.storeBusy == item.ID {
				ui.Spinner(c)
				return
			}
			if has && ghostBtn(c, "卸载").Disabled(a.storeBusy != "").Label("卸载"+item.Name).Height(32).Padding(0, 6).Clicked() {
				a.changePlugin(view, item, true)
			}
			if item.Version != "" && (!has || update) {
				action := "安装"
				if update {
					action = "更新"
				}
				if secondaryBtn(c, action, btnConfirm).Disabled(a.storeBusy != "").Label(action+item.Name).Height(32).Padding(0, 10).Clicked() {
					a.changePlugin(view, item, false)
				}
			}
		})
	})
}

// permissionLabels 按固定的权限顺序拼接展示文本，未知权限不显示。
func permissionLabels(names []string) string {
	var labels []string
	for _, p := range sdk.Permissions {
		if slices.Contains(names, p.Name) {
			labels = append(labels, p.Description)
		}
	}
	return strings.Join(labels, "、")
}

// loadLocalStore 重新读取本地插件的安装状态，仅在开发模式且本地调试开启时使用。
func (a *app) loadLocalStore() {
	if !devMode || !a.settings.LocalDebug || a.localStorePage.manager.Dir == "" {
		return
	}
	manager := a.localStorePage.manager
	update := func(fn func()) {
		if a.win != nil {
			a.win.Update(fn)
			return
		}
		fn()
	}
	go func() {
		states, err := manager.Load()
		if err != nil {
			log.Printf("恢复本地插件：%v", err)
		}
		update(func() {
			if a.quitting {
				return
			}
			a.localStorePage.installed = states
			a.localStorePage.ready = true
			a.syncPlugins()
		})
	}()
}

// setLocalDebug 切换本地调试：开启只显示本地插件入口并加载本地安装，
// 关闭只显示插件商店并卸下本地插件覆盖，二者互不干扰。
func (a *app) setLocalDebug(on bool) {
	if a.settings.LocalDebug == on {
		return
	}
	a.settings.LocalDebug = on
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	if on {
		if a.section == "store" {
			a.section = "local-store"
			a.loadStore(&a.localStorePage, false)
		}
		a.startDevWatch()
		a.loadLocalStore()
		a.toast("本地调试已开启，侧栏只显示本地插件")
		return
	}
	if a.section == "local-store" {
		a.section = "store"
		a.loadStore(&a.storePage, false)
	}
	a.stopDevWatch()
	a.localStorePage.installed = map[string]store.State{}
	a.localStorePage.ready = false
	a.syncPlugins()
	a.toast("本地调试已关闭，侧栏只显示插件商店")
}
