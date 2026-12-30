package main

import (
	"context"
	"errors"

	"slices"
	"strings"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"toolbox/internal/store"
)

type customPage struct {
	manager                 store.Manager
	items                   map[string]store.Custom
	failures                map[string]string
	guideDetail             string
	message, projectMessage string
	confirm                 *customRequest
}

type customRequest struct {
	item                       store.Custom
	keyword                    string
	remove, downgradeConfirmed bool
}

func (a *app) isCustom(id string) bool {
	item, ok := a.custom.items[id]
	return ok && a.plugins[id] != nil && a.plugins[id].manifest.Entry == item.Runtime().Entry
}

func (a *app) pickCustom() {
	if a.storeBusy != "" || !a.storePage.ready {
		return
	}
	a.storeBusy = ":import"
	a.custom.message = ""
	manager := a.custom.manager
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "安装本地插件", ButtonLabel: "选择", Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
		var item store.Custom
		if err == nil && len(paths) > 0 {
			item, err = manager.PrepareCustom(paths[0])
		}
		a.win.Update(func() {
			a.storeBusy = ""
			if err != nil {
				a.custom.message = "导入失败：" + err.Error()
				return
			}
			if item.Dir == "" {
				return
			}
			if a.quitting {
				go item.Discard()
				return
			}
			a.custom.confirm = &customRequest{item: item, keyword: pluginKeywordFor(a.settings, item.Runtime())}
		})
	}()
}

func (a *app) changeCustom(req customRequest) {
	item := req.item
	id := item.Key()
	old := a.custom.items[id]
	var p *devPlugin
	if a.isCustom(id) {
		p = a.plugins[id]
	}
	manager, ctx := a.custom.manager, a.storePage.ctx
	a.storeBusy = id
	a.custom.message = ""
	a.custom.confirm = nil
	go func() {
		var err error
		if p != nil && p.process.Running() {
			check, cancel := context.WithTimeout(ctx, 4*time.Second)
			status, e := p.process.Call(check, sdk.Command{Action: "status"})
			cancel()
			if e != nil {
				err = e
			} else if status.Visible || status.Busy {
				err = errors.New("请先关闭插件窗口并等待任务完成")
			} else {
				p.process.Close()
			}
		}
		next := item
		if err == nil {
			if req.remove {
				err = manager.RemoveCustom(item)
			} else {
				next, err = manager.CommitCustom(item, old)
			}
		}
		if err != nil && !req.remove {
			item.Discard()
		}
		a.win.Update(func() {
			a.storeBusy = ""
			if a.quitting {
				return
			}
			if err != nil {
				a.custom.message = "操作失败：" + err.Error()
				return
			}
			delete(a.custom.failures, id)
			if req.remove {
				delete(a.custom.items, id)
			} else {
				a.custom.items[id] = next
				a.storePage.query = ""
				a.storePage.filter = localFilter
				if req.keyword != pluginKeywordFor(a.settings, item.Runtime()) {
					if a.settings.PluginKeywords == nil {
						a.settings.PluginKeywords = map[string]string{}
					}
					a.settings.PluginKeywords[id] = req.keyword
					if e := a.persist(); e != nil {
						a.custom.message = "保存触发词失败：" + e.Error()
					}
				}
			}
			a.syncPlugins()
			if req.remove {
				a.toast("已卸载 " + item.Name)
			} else {
				a.toast("已安装 " + item.Name + " v" + item.Version)
			}
		})
	}()
}

func (a *app) customModal(c *ui.Context) {
	if a.projectPrompt != nil {
		a.projectModal(c, a.projectPrompt)
		return
	}
	if a.custom.guideDetail != "" {
		a.guideModal(c)
		return
	}
	req := a.custom.confirm
	if req == nil {
		return
	}
	p := req.item
	id := p.Key()
	old := a.custom.items[id]
	action, style := "安装", btnConfirm
	detail := "版本 " + p.Version + "  ·  " + p.Platform
	downgrade := false
	if req.remove {
		action, style = "卸载", btnDanger
		detail = "卸载后保留已有配置。"
	} else if old.Dir != "" {
		detail = "v" + old.Version + " → v" + p.Version
		switch {
		case old.Version == p.Version:
			action = "重新安装"
		case store.Newer(old.Version, p.Version):
			action, style, downgrade = "降级", btnDanger, true
		default:
			action = "更新"
		}
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(420).Gap(8).Children(func() {
			ui.Text(c, action+"「"+p.Name+"」").FontSize(18).Bold().MaxLines(2)
			ui.Text(c, detail).FontSize(13).TextColor(colTextSoft)
			reason := ""
			if !req.remove {
				author := p.Author
				if author == "" {
					author = "未填写"
				}
				ui.Text(c, "作者："+author+"   ·   "+p.ID).FontSize(13).MaxLines(2)
				if old.Dir != "" && old.Author != p.Author {
					ui.Text(c, "作者已变化，原作者："+old.Author).TextColor(colDanger).MaxLines(2)
				}
				ui.Text(c, "声明的权限").FontSize(13).Bold()
				if len(p.Permissions) == 0 {
					ui.Text(c, "未声明权限").FontSize(12).TextColor(colTextSoft)
				} else {
					ui.Scroll(c.Key("custom-permissions")).MaxHeight(104).Children(func() {
						ui.Column(c).Gap(4).Children(func() {
							for _, name := range p.Permissions {
								label := sdk.PermissionLabel(name)
								if old.Dir != "" && !slices.Contains(old.Permissions, name) {
									label = "新增 · " + label
								}
								ui.Text(c, label).FontSize(13)
							}
						})
					})
				}
				ui.Text(c, "插件未经官方审核，运行时拥有当前用户的访问权限。宿主没有系统沙箱，权限声明无法限制实际访问。请仅安装可信来源的插件。").FontSize(13).TextColor(colDanger)
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "触发词").FontSize(13)
					ui.TextInput(c.Key("custom-keyword"), &req.keyword).Label("自定义插件触发词").Grow(1).Height(32)
				})
				reason = a.pluginKeywordConflict(id, req.keyword)
				if downgrade && req.downgradeConfirmed {
					ui.Text(c, "旧版可能无法读取新版配置，仍要降级吗？").TextColor(colDanger).FontSize(13)
				}
			}
			if q := a.plugins[id]; q != nil {
				if !a.isCustom(id) && !req.remove {
					reason = "该标识已被其他来源的插件占用"
				}
				if a.isCustom(id) && q.pending > 0 {
					reason = "请等待插件调用完成"
				}
			}
			if a.debugging(id) {
				reason = "请先停止项目调试"
			}
			if reason != "" {
				ui.Text(c, reason).FontSize(12).TextColor(colDanger)
			}
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				if secondaryBtn(c, "取消").Clicked() {
					open = false
				}
				label := action
				if downgrade && req.downgradeConfirmed {
					label = "确认降级"
				}
				if secondaryBtn(c, label, style).Disabled(reason != "" || a.storeBusy != "").Clicked() {
					if downgrade && !req.downgradeConfirmed {
						req.downgradeConfirmed = true
						return
					}
					req.keyword = strings.TrimSpace(req.keyword)
					a.changeCustom(*req)
					open = false
				}
			})
		})
	})
	if !open && a.custom.confirm != nil {
		a.custom.confirm = nil
		if !req.remove {
			go p.Discard()
		}
	}
}

func (a *app) customSection(c *ui.Context) {
	busy := a.storeBusy != "" || !a.storePage.ready
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "插件开发").FontSize(25).Bold()
		ui.Spacer(c)
		if primaryBtn(c, "添加项目").Tooltip("选择插件源码目录，自动编译并热重载").Disabled(busy).Clicked() {
			a.pickProject("", false)
		}
	})
	if msg := a.custom.projectMessage; msg != "" {
		ui.Text(c, msg).FontSize(13).TextColor(colDanger)
	}
	a.projectRows(c, busy)
	a.customGuide(c)
}

func (a *app) localPluginCard(c *ui.Context, id string) {
	page := &a.custom
	p := page.items[id]
	ui.Row(c.Key("custom-row-"+id)).Height(80).AlignItems(ui.Center).Gap(10).Padding(0, 14).Background(colCard).Radius(12).Border(1, colLine).Children(func() {
		iconTile(c, "folder", 32, 8, colAccentSoft, colAccentStr)
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.Name).Bold().FontSize(15).MaxLines(1).MinWidth(0).Tooltip(p.Name)
				pill(c, "本地", colAccentSoft, colAccentStr)
				pill(c, "v"+p.Version, colBgSoft, colTextSoft)
			})
			desc := p.Description
			if desc == "" {
				desc = p.ID
			}
			if a.debugging(id) {
				desc = "请先停止调试再卸载"
			} else if !a.isCustom(id) {
				desc = "标识或触发词冲突，请重新安装并调整。"
			} else if msg := page.failures[id]; msg != "" {
				desc = "调用失败：" + msg
			} else if _, conflict := a.findHotkeyConflict("plugin-" + id); conflict {
				desc = "快捷键冲突，请在功能中心修改。"
			}
			ui.Text(c, desc).FontSize(12).TextColor(colTextMuted).MaxLines(1).Tooltip(desc + " · " + p.ID + " " + p.Author)
		})
		if ghostBtn(c, "详情").Label("详情" + p.Name).Clicked() {
			a.openDetails(store.Plugin{Manifest: p.Manifest, Version: p.Version, MinHost: p.MinHost}, p.Version, true)
		}
		if ghostBtn(c, "卸载").TextColor(colDanger).Label("卸载" + p.Name).Disabled(a.storeBusy != "" || a.debugging(id)).Clicked() {
			page.confirm = &customRequest{item: p, remove: true}
		}
	})
}
