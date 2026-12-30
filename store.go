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

// 商店只展示官方索引和安装记录。
type storeBatch struct {
	items   []store.Plugin
	current int
	failed  []string
}
type storeView struct {
	batch        *storeBatch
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
}

func (v *storeView) key() string {
	return "store"
}

// 提醒覆盖全部已安装插件，不受当前搜索和分类筛选影响。
func (v *storeView) hasUpdates() bool {
	return slices.ContainsFunc(v.catalog.Plugins, v.canUpdate)
}

func (v *storeView) canUpdate(item store.Plugin) bool {
	current := v.installed[item.ID].Current
	return current.ID != "" && item.APIVersion == sdk.APIVersion && store.Newer(item.Version, current.Version) && v.manager.Verify(item) == nil
}

func (a *app) updateCandidates(view *storeView) []store.Plugin {
	var items []store.Plugin
	for _, item := range view.catalog.Plugins {
		if view.canUpdate(item) && !a.debugging(item.ID) {
			items = append(items, item)
		}
	}
	return items
}

func (a *app) initStore() {
	host, _, _ := strings.Cut(appVersion(), "-")
	base := filepath.Dir(a.configPath)

	online := store.Manager{Dir: filepath.Join(base, "store"), Host: host, Platform: storePlatform}
	custom := store.Manager{Dir: filepath.Join(base, "custom-plugins"), Host: host, Platform: storePlatform}
	a.custom.manager = custom
	a.storePage.manager = online
	go func() {
		projects, projectErr := readProjects(base)
		packages, customErr := custom.LoadCustom()

		states, err := online.Load()
		if err != nil {
			log.Printf("恢复商店插件：%v", err)
		}
		a.win.Update(func() {
			if a.quitting {
				return
			}
			a.projects = projects
			if projectErr != nil {
				a.custom.projectMessage = projectErr.Error()
			}
			a.custom.items = packages
			if customErr != nil {
				a.custom.message = customErr.Error()
			}
			a.storePage.installed = states
			a.storePage.ready = true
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
			if a.storeBusy != "" || view.batch != nil {
				view.refreshTimer.Reset(5 * time.Minute)
				return
			}
			a.loadStore(view, storeAutomatic)
		})
	})
	view.refreshTimer = timer
	context.AfterFunc(ctx, func() { timer.Stop() })
}

// syncPlugins 优先使用当前调试项目，同 ID 只注册一份。
func (a *app) syncPlugins() {
	list := slices.Clone(a.devManifests)
	devCount := len(list)
	seen := make(map[string]bool, devCount)
	for _, m := range list {
		seen[m.ID] = true
	}
	view := &a.storePage
	for id, state := range view.installed {
		if seen[id] {
			continue
		}
		seen[id] = true
		list = append(list, view.manager.Manifest(state.Current))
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

func (a *app) batchConfirmModal(c *ui.Context, view *storeView) {
	b := view.batch
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(460).Gap(14).Children(func() {
			ui.Text(c, fmt.Sprintf("更新 %d 个插件？", len(b.items))).FontSize(18).Bold()
			_, h := c.Size()
			ui.Scroll(c.Key("batch-updates")).MaxHeight(h - 220).Children(func() {
				ui.Column(c).Gap(12).Children(func() {
					for _, item := range b.items {
						old := view.installed[item.ID].Current
						ui.Column(c).Gap(6).Background(colBgSoft).Padding(12).Radius(10).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, item.Name).Grow(1).MinWidth(0).Bold()
								ui.Text(c, "v"+old.Version+" → v"+item.Version).FontSize(12).TextColor(colTextSoft)
							})
							for _, perm := range sdk.Permissions {
								if slices.Contains(item.Permissions, perm.Name) {
									label := "权限：" + perm.Label
									color := colTextMuted
									if !slices.Contains(old.Permissions, perm.Name) {
										label = "新增权限：" + perm.Label
										color = colAccentStr
									}
									ui.Text(c, label+" · "+perm.Description).FontSize(12).TextColor(color)
								}
							}
							if item.ReleaseNotes != "" {
								versionText(c, item.ReleaseNotes)
							}
						})
					}
				})
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if secondaryBtn(c, "取消").Clicked() {
					open = false
				}
				if primaryBtn(c, "确认更新").Disabled(a.storeBusy != "" || view.refreshing || !view.ready).Clicked() {
					a.nextUpdate(view)
				}
			})
		})
	})
	if !open && b.current == 0 {
		view.batch = nil
	}
}

// 每项结束后在主线程接续，沿用单插件的占用检查和安装锁。
func (a *app) nextUpdate(view *storeView) {
	b := view.batch
	if b.current == len(b.items) {
		view.batch = nil
		msg := fmt.Sprintf("已更新 %d 个插件", len(b.items)-len(b.failed))
		if len(b.failed) > 0 {
			msg += "，未更新：" + strings.Join(b.failed, "、")
		}
		a.notify(msg)
		return
	}
	item := b.items[b.current]
	b.current++
	a.changePlugin(view, item, false)
}

func (a *app) storeConfirmModal(c *ui.Context) {
	if b := a.storePage.batch; b != nil && b.current == 0 {
		a.batchConfirmModal(c, &a.storePage)
		return
	}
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
						versionText(c, item.ReleaseNotes)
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
	finish := func(err error) {
		if err != nil {
			log.Printf("插件 %s 操作失败：%v", id, err)
		}
		if b := view.batch; b != nil && b.current > 0 {
			if err != nil {
				b.failed = append(b.failed, item.Name)
			}
			a.nextUpdate(view)
		} else if err != nil {
			a.notify(err.Error())
		}
	}
	if a.debugging(id) {
		finish(errors.New("请先停止调试"))
		return
	}
	resident := nativeTool(id) || id == aiSupplierID || p != nil && (p.manifest.Capabilities.Settings || p.manifest.Capabilities.Search)
	if p != nil && p.pending > 0 {
		finish(errors.New("请等待插件请求完成"))
		return
	}
	if p != nil && p.process.Running() && !resident {
		finish(errors.New("请先关闭" + item.Name))
		return
	}
	if !remove && id != "vscode" && id != "trae" && id != "fork" && !nativeTool(id) && item.Type == "" && a.plugins[id] == nil && (a.imageCompressCommandConflict(item.Keyword) != "" || strings.EqualFold(item.Keyword, a.imageCompressCommand()) || a.isBuiltinCommand(item.Name)) {
		finish(errors.New("插件触发词已被占用"))
		return
	}
	a.storeBusy = id
	manager, ctx := view.manager, view.ctx
	go func() {
		next := old
		var err error
		// 常驻窗口关闭后进程仍在。先确认没有任务、蒙层或贴图，再释放包文件。
		if resident && p != nil && p.process.Running() {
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
				err = fmt.Errorf("插件操作失败：%w", err)
			}
			finish(err)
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

const localFilter = "本地插件"

func (a *app) storeSection(c *ui.Context, view *storeView) {
	title := "插件商店"
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(25).Bold()
		ui.Spacer(c)
		if primaryBtn(c, "安装本地插件").MinHeight(34).Radius(8).Padding(0, 12).Tooltip("从本地 ZIP 文件安装插件").Disabled(!view.ready || a.storeBusy != "").Clicked() {
			a.pickCustom()
		}
		ui.Box(c).Width(8)
		updates := a.updateCandidates(view)
		updateLabel := "一键更新"
		if b := view.batch; b != nil && b.current > 0 {
			updateLabel = fmt.Sprintf("更新中 %d/%d", b.current, len(b.items))
		}
		if secondaryBtn(c, updateLabel).MinHeight(34).Height(34).Radius(8).Padding(0, 12).Tooltip("更新所有兼容的已安装商店插件，跳过调试中的插件").Disabled(!view.ready || view.refreshing || a.storeBusy != "" || len(updates) == 0).Clicked() {
			view.batch = &storeBatch{items: updates}
		}
		ui.Box(c).Width(8)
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
		ui.TextInput(c.Key(view.key()+"-search"), &view.query).Label("搜索插件").Placeholder("搜索插件名称、ID 或触发词").Width(248).MinWidth(120).Shrink(1).Height(34)
	})
	if msg := a.custom.message; msg != "" {
		ui.Text(c, msg).FontSize(13).TextColor(colDanger)
	}
	items, installed := a.storeItems(view)
	query := strings.ToLower(strings.TrimSpace(view.query))
	var local []string
	for id, p := range a.custom.items {
		if strings.Contains(strings.ToLower(p.ID+" "+p.Name+" "+pluginKeywordFor(a.settings, p.Runtime())+" "+p.Author), query) {
			local = append(local, id)
		}
	}
	slices.Sort(local)
	counts := map[string]int{localFilter: len(local)}
	for _, item := range items {
		counts[item.CategoryID()]++
	}
	ui.Row(c).AlignItems(ui.Center).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
		categoryTabs(c, a.contentWidth(c), 36, &view.filter, counts, len(items)+len(local), "已安装", installed+len(local))
	})
	if len(a.settings.PendingPlugins) > 0 {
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
	if view.filter != "" && view.filter != "已安装" && view.filter != localFilter {
		local = nil
	}
	if len(items)+len(local) == 0 {
		label := "暂无插件"
		if strings.TrimSpace(view.query) != "" {
			label = "没有匹配的插件"
		} else if view.filter == "已安装" {
			label = "暂无已安装的插件"
		} else if view.filter == localFilter {
			label = "暂无本地插件"
		}
		ui.Column(c).Height(180).Center().Gap(12).Children(func() {
			ui.Icon(c, icon("store")).FontSize(32).TextColor(colTextMuted)
			ui.Text(c, label).FontSize(14).TextColor(colTextMuted)
		})
		return
	}
	// 列容器不带内边距，让空位与实际卡片参与等宽分配。
	for start := 0; start < len(items)+len(local); start += 2 {
		ui.Row(c).Gap(12).Children(func() {
			for i := start; i < start+2; i++ {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					if i < len(items) {
						a.storeCard(c, view, items[i])
					} else if i-len(items) < len(local) {
						a.localPluginCard(c, local[i-len(items)])
					}
				})
			}
		})
	}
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
	update := has && store.Newer(item.Version, installed.Version)
	version := item.Version
	if has {
		version = installed.Version
	}
	desc := item.Description
	if desc == "" {
		desc = item.ID
	}
	if p != nil && p.process.Development {
		desc = "本地开发版生效中 · " + desc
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
		showAction := func(action string) {
			tip := action + " v" + item.Version
			if permissions != "" {
				tip += " · 权限：" + permissions
			}
			if ui.Button(c, action).Disabled(a.storeBusy != "" || a.debugging(item.ID)).Label(action+item.Name).Tooltip(tip).
				MinHeight(28).Height(28).Padding(0, 8).Radius(8).FontSize(12).
				Background(colAccentSoft).TextColor(colAccentStr).Border(0, ui.Transparent).Clicked() {
				a.storeConfirm = &pluginConfirmation{view: view, item: item}
			}
		}
		if update && item.Version != "" {
			showAction("更新")
		}
		if ghostBtn(c, "详情").Label("详情" + item.Name).Clicked() {
			a.openDetails(item, installed.Version, false)
		}
		if has && ghostBtn(c, "卸载").Label("卸载"+item.Name).TextColor(colDanger).Disabled(a.storeBusy != "" || a.debugging(item.ID)).Clicked() {
			a.storeConfirm = &pluginConfirmation{view: view, item: installed, remove: true}
		}
		if !has && item.Version != "" {
			showAction("安装")
		}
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
