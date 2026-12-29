package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/ShakePeng/toolbox/sdk"
	"log"
	"maps"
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
const storeRefreshInterval = 12 * time.Hour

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
	icons        map[string]*ui.SVG
	ctx          context.Context
	manager      store.Manager
	installed    map[string]store.State
	ready        bool
	catalog      store.Catalog
	query        string
	filter       string
	request      int
	failed       bool
	refreshing   bool
	refreshTimer *time.Timer
	local        bool
}

func (v *storeView) key() string {
	if v.local {
		return "local-store"
	}
	return "store"
}

// 提醒覆盖全部已安装插件，不受当前搜索和分类筛选影响。
func (v *storeView) hasUpdates() bool {
	for _, item := range v.catalog.Plugins {
		current := v.installed[item.ID].Current
		if current.ID != "" && item.APIVersion == sdk.APIVersion &&
			store.Newer(item.Version, current.Version) && v.manager.Verify(item) == nil {
			return true
		}
	}
	return false
}

func (a *app) initStore() {
	host, _, _ := strings.Cut(appVersion(), "-")
	base := filepath.Dir(a.configPath)
	// 线上商店在开发版也允许联网下载；本地商店只读本机候选包。
	online := store.Manager{Dir: filepath.Join(base, "store"), Host: host, Platform: storePlatform}
	local := store.Manager{Dir: filepath.Join(base, "local-store"), Host: host, Platform: storePlatform, Local: true}
	custom := store.Manager{Dir: filepath.Join(base, "custom-plugins"), Host: host, Platform: storePlatform}
	a.custom.manager = custom
	a.storePage.manager = online
	a.storePage.local = false
	a.localStorePage.manager = local
	a.localStorePage.local = true
	localDebug := devMode && a.settings.LocalDebug
	go func() {
		packages, customErr := custom.LoadCustom()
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
			a.custom.items = packages
			if customErr != nil {
				a.custom.message = customErr.Error()
			}
			a.storePage.installed = states
			a.storePage.ready = true
			if localDebug {
				a.localStorePage.installed = localStates
				a.localStorePage.ready = true
			}
			a.syncPlugins()
			a.resumeUpgrade(false)
			a.loadStore(&a.storePage, storeCached)
		})
	}()
}

// 手动刷新和自动刷新共用一个计时器，避免两次请求紧挨着发生。
func (a *app) scheduleStoreRefresh(delay time.Duration) {
	view := &a.storePage
	if view.refreshTimer != nil {
		view.refreshTimer.Reset(delay)
		return
	}
	ctx := view.ctx
	timer := time.AfterFunc(delay, func() {
		a.win.Update(func() {
			if a.quitting || ctx.Err() != nil || view.refreshing {
				return
			}
			if a.storeBusy != "" || devMode && a.settings.LocalDebug {
				view.refreshTimer.Reset(5 * time.Minute)
				return
			}
			a.loadStore(view, storeAutomatic)
		})
	})
	view.refreshTimer = timer
	context.AfterFunc(ctx, func() { timer.Stop() })
}

// syncPlugins 按 dev-plugins > local-store > store 的优先级合并插件，同 ID 只注册一份。
func (a *app) syncPlugins() {
	var list []sdk.Manifest
	if devMode && a.settings.LocalDebug {
		list = slices.Clone(a.devManifests)
	}
	devCount := len(list)
	seen := make(map[string]bool, devCount)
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
	slices.SortStableFunc(list[devCount:], func(a, b sdk.Manifest) int { return strings.Compare(a.ID, b.ID) })
	for _, id := range slices.Sorted(maps.Keys(a.custom.items)) {
		if !seen[id] {
			list = append(list, a.custom.items[id].Runtime())
		}
	}
	a.applyPlugins(a.storePage.ctx, list)
}

type pluginConfirmation struct {
	view   *storeView
	item   store.Plugin
	remove bool
}

func (a *app) storeConfirmModal(c *ui.Context) {
	req := a.storeConfirm
	if req == nil {
		return
	}
	view, item := req.view, req.item
	current := view.installed[item.ID].Current
	action, style := "安装", btnConfirm
	detail := "安装版本 v" + item.Version
	if req.remove {
		action, style = "卸载", btnDanger
		detail = "卸载后将无法使用该插件。已有配置会保留，重新安装后可继续使用。"
	} else if current.ID != "" {
		action = "更新"
		detail = "从 v" + current.Version + " 更新至 v" + item.Version
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(360).Gap(14).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				a.storePluginIcon(c, view, item)
				ui.Text(c, action+"「"+item.Name+"」？").Grow(1).MinWidth(0).FontSize(18).Bold()
			})
			ui.Text(c, detail).FontSize(14).TextColor(colTextSoft)
			if !req.remove && current.ID != "" && strings.TrimSpace(item.ReleaseNotes) != "" {
				ui.Scroll(c.Key("changes-" + item.ID)).MaxHeight(144).Children(func() {
					ui.Column(c).Gap(6).Children(func() {
						for line := range strings.SplitSeq(item.ReleaseNotes, "\n") {
							line = strings.TrimSpace(line)
							if line == "" {
								continue
							}
							if title, ok := strings.CutPrefix(line, "### "); ok {
								ui.Text(c, title).FontSize(13).Bold()
								continue
							}
							if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
								line = "• " + line[2:]
							}
							ui.Text(c, line).FontSize(13).TextColor(colTextSoft)
						}
					})
				})
			}
			if !req.remove && len(item.Permissions) > 0 {
				ui.Scroll(c.Key("permissions-" + item.ID)).MaxHeight(220).Children(func() {
					ui.Column(c).Gap(8).Children(func() {
						for _, p := range sdk.Permissions {
							if !slices.Contains(item.Permissions, p.Name) {
								continue
							}
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, p.Label).FontSize(13).Bold()
								ui.Text(c, p.Description).Grow(1).MinWidth(0).FontSize(12).TextColor(colTextSoft)
								if current.ID != "" && !slices.Contains(current.Permissions, p.Name) {
									ui.Text(c, "新增").FontSize(12).Bold().TextColor(colAccentStr)
								}
							})
						}
					})
				})
			}
			ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
				if secondaryBtn(c, "取消").Clicked() {
					open = false
				}
				if secondaryBtn(c, action, style).Label("确认" + action).Disabled(a.storeBusy != "" || !view.ready).Clicked() {
					open = false
					a.changePlugin(view, item, req.remove)
				}
			})
		})
	})
	if !open {
		a.storeConfirm = nil
	}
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
			err = manager.Remove(old.Current)
			if err == nil {
				next = store.State{}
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

type storeLoadMode int

const (
	storeCached storeLoadMode = iota
	storeManual
	storeAutomatic
)

func (a *app) loadStore(view *storeView, mode storeLoadMode) {
	if a.win == nil || a.configPath == "" || view.refreshing {
		return
	}
	view.request++
	request := view.request
	path := filepath.Join(view.manager.Dir, "index.json")
	manager, ctx := view.manager, view.ctx
	onlineRefresh := mode != storeCached && !manager.Local
	firstRead := !manager.Local && view.refreshTimer == nil
	if onlineRefresh {
		view.refreshing = true
	}
	go func() {
		var catalog store.Catalog
		var err error
		var modified time.Time
		// 本地商店只读磁盘上的候选索引；线上商店的刷新才联网。
		if onlineRefresh {
			catalog, err = manager.Refresh(ctx)
		} else {
			f, e := os.Open(path)
			err = e
			if err == nil {
				defer f.Close()
				catalog, err = store.Read(f)
				if err == nil && firstRead {
					if info, statErr := f.Stat(); statErr == nil {
						modified = info.ModTime()
					} else {
						log.Printf("读取插件索引时间失败：%v", statErr)
					}
				}
			} else if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			log.Printf("读取插件索引失败：%v", err)
		}
		a.win.Update(func() {
			if a.quitting || request != view.request {
				return
			}
			view.refreshing = false
			if onlineRefresh {
				a.scheduleStoreRefresh(storeRefreshInterval)
			} else if firstRead {
				// 首次读取磁盘缓存时按其剩余有效期计时，切换页面不重置。
				a.scheduleStoreRefresh(storeRefreshDelay(modified))
			}
			if mode != storeAutomatic || err == nil {
				view.failed = err != nil
			}
			if err == nil {
				view.catalog = catalog
				view.icons = map[string]*ui.SVG{}
				for _, item := range catalog.Plugins {
					view.icons[item.ID] = parsePluginIcon(item.IconSVG)
				}
			}
			if onlineRefresh && mode == storeManual {
				if err != nil {
					a.notify("刷新插件索引失败：" + err.Error())
				} else {
					a.notify("插件索引已更新")
				}
			}
		})
	}()
}

func storeRefreshDelay(modified time.Time) time.Duration {
	return min(storeRefreshInterval, max(0, time.Until(modified.Add(storeRefreshInterval))))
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
		label := "刷新插件索引"
		if view.refreshing {
			label = "刷新中…"
		}
		refresh := ui.Button(c.Key(view.key()+"-refresh"), "").Label(label).Tooltip(label).
			Size(34, 34).Padding(0).Radius(9).Background(colCard).Border(1, colLineStrong).Center().
			Disabled(view.refreshing || a.storeBusy != "")
		refresh.Children(func() {
			arrow := ui.Icon(c, icon("store-refresh")).FontSize(18).TextColor(colAccentStr)
			if view.refreshing {
				c.AnimationFrame()
				arrow.Rotate(float32(c.Now().Nanosecond()) * 360 / 1e9)
			}
		})
		if refresh.Clicked() {
			a.loadStore(view, storeManual)
		}
		ui.Box(c).Width(8)
		ui.TextInput(c.Key(view.key()+"-search"), &view.query).Label("搜索插件").Placeholder("搜索插件名称、ID 或触发词").Width(248).Height(34)
	})
	if view.local {
		ui.Text(c, "只读取本机插件包，不访问网络。导入：go run ./cmd/store-preview ../toolbox-plugins/.dev/packages/*/v0.1.0/index.json").FontSize(12).TextColor(colTextMuted)
		a.devPluginsBlock(c)
	}
	items, installed := a.storeItems(view)
	counts := make(map[string]int)
	for _, item := range items {
		counts[item.CategoryID()]++
	}
	ui.Row(c).AlignItems(ui.Center).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
		categoryTabs(c, a.contentWidth(c), 36, &view.filter, counts, len(items), "已安装", installed)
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
	if view.filter == "已安装" {
		items = slices.DeleteFunc(items, func(p store.Plugin) bool {
			state, ok := view.installed[p.ID]
			return !ok || state.Current.ID == ""
		})
	} else if view.filter != "" {
		items = slices.DeleteFunc(items, func(p store.Plugin) bool { return p.CategoryID() != view.filter })
	}
	if len(items) == 0 {
		label := "暂无插件"
		if view.local {
			label = "还没有导入本地插件包"
		}
		if strings.TrimSpace(view.query) != "" {
			label = "没有匹配的插件"
		} else if view.filter == "已安装" {
			label = "暂无已安装的插件"
		}
		ui.Column(c).Height(180).Center().Gap(12).Children(func() {
			ui.Icon(c, icon("store")).FontSize(32).TextColor(colTextMuted)
			ui.Text(c, label).FontSize(14).TextColor(colTextMuted)
		})
		return
	}
	// 列容器不带内边距，让空位与实际卡片参与等宽分配。
	for row := range slices.Chunk(items, 2) {
		ui.Row(c).Gap(12).Children(func() {
			for i := range 2 {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					if i < len(row) {
						a.storeCard(c, view, row[i])
					}
				})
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

func (a *app) storePluginIcon(c *ui.Context, view *storeView, item store.Plugin) {
	if item.Type != "" {
		id := item.ID
		if id == "web-search" {
			id = "websearch"
		}
		featureIcon(c, id)
	} else if p := a.plugins[item.ID]; p != nil {
		pluginIcon(c, p.icon, 32)
	} else {
		pluginIcon(c, view.icons[item.ID], 32)
	}
}

func (a *app) storeCard(c *ui.Context, view *storeView, item store.Plugin) {
	p := a.plugins[item.ID]
	installed := view.installed[item.ID].Current
	has := installed.ID != ""
	active := p != nil && (!has || p.manifest.Entry != view.manager.Manifest(installed).Entry)
	update := has && store.Newer(item.Version, installed.Version)
	version := item.Version
	if has {
		version = installed.Version
	}
	desc := item.Description
	if desc == "" {
		desc = item.ID
	}
	if active || p != nil && p.process.Development {
		if note := a.activeSource(p); note != "" {
			desc = note + " · " + desc
		}
	}
	permissions := permissionLabels(item.Permissions)
	ui.Row(c.Key(view.key()+"-card-"+item.ID)).Height(80).Padding(0, 14).Gap(10).AlignItems(ui.Center).
		Radius(12).Background(colCard).Border(1, colLine).Children(func() {
		a.storePluginIcon(c, view, item)
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, item.Name).FontSize(15).Bold().MinWidth(0).MaxLines(1).Tooltip(item.Name)
				if version != "" {
					ui.Text(c, "v"+version).FontSize(11).TextColor(colTextMuted).Shrink(0)
				}
			})
			ui.Text(c, desc).FontSize(12).TextColor(colTextSoft).MaxLines(1).Tooltip(desc)
		})
		if a.storeBusy == item.ID {
			ui.Spinner(c)
			return
		}
		if item.Version != "" && (!has || update) {
			action := "安装"
			if update {
				action = "更新"
			}
			tip := action + " v" + item.Version
			if permissions != "" {
				tip += " · 权限：" + permissions
			}
			if ui.Button(c, action).Disabled(a.storeBusy != "").Label(action+item.Name).Tooltip(tip).
				MinHeight(26).Height(26).Padding(0, 9).Radius(7).FontSize(12).
				Background(colAccentSoft).TextColor(colAccentStr).Border(0, ui.Transparent).Clicked() {
				a.storeConfirm = &pluginConfirmation{view: view, item: item}
			}
		} else if has {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Icon(c, icon("check")).FontSize(15).TextColor(colSuccess)
				ui.Text(c, "已安装").FontSize(12).TextColor(colSuccess)
			})
		}
		ghostBtn(c.Key("more-"+item.ID), "•••").Label(item.Name+"更多操作").Tooltip("插件信息与操作").Size(28, 28).Border(0, ui.Transparent).Padding(0).Menu(func(m *ui.Menu) {
			m.Item(item.ID).Disabled(true)
			if item.Keyword != "" && item.ID != "translate" && item.ID != "screenshot" {
				m.Item("触发词：" + item.Keyword).Disabled(true)
			}
			if item.Hotkey != "" {
				m.Item("快捷键：" + formatHotkey(item.Hotkey)).Disabled(true)
			}
			if permissions != "" {
				m.Item("权限：" + permissions).Disabled(true)
			}
			if size := item.Assets[storePlatform].Size; size > 0 && (!has || update) {
				label := fmt.Sprintf("%d B", size)
				if size >= 1000 {
					label = fmt.Sprintf("%.1f KB", float64(size)/1e3)
				}
				if size >= 1e6 {
					label = fmt.Sprintf("%.1f MB", float64(size)/1e6)
				}
				m.Item("下载大小：" + label).Disabled(true)
			}
			if has {
				m.Separator()
				if m.Item("卸载").Danger().Disabled(a.storeBusy != "").Chosen() {
					a.storeConfirm = &pluginConfirmation{view: view, item: installed, remove: true}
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
			labels = append(labels, p.Label)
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
			a.loadStore(&a.localStorePage, storeCached)
		}
		a.startDevWatch()
		a.loadLocalStore()
		a.toast("本地调试已开启，侧栏只显示本地插件")
		return
	}
	if a.section == "local-store" {
		a.section = "store"
		a.loadStore(&a.storePage, storeCached)
	}
	a.stopDevWatch()
	a.localStorePage.installed = map[string]store.State{}
	a.localStorePage.ready = false
	a.syncPlugins()
	a.toast("本地调试已关闭，侧栏只显示插件商店")
}
