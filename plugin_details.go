package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"log"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"toolbox/internal/store"
)

func versionText(c *ui.Context, notes string) {
	for line := range strings.SplitSeq(notes, "\n") {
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
}

type pluginDetails struct {
	item                    store.Plugin
	installed               string
	local, history, loading bool
	data                    store.Details
}

func (a *app) openDetails(item store.Plugin, installed string, local bool) {
	d := &pluginDetails{item: item, installed: installed, local: local}
	a.details = d
	if local || a.win == nil {
		return
	}
	d.loading = true
	manager, ctx := a.storePage.manager, a.storePage.ctx
	go func() {
		var data store.Details
		var err error
		// 开发构建可预览尚未发布的详情，正式版只使用官方数据和缓存。
		if v3Development {
			_, file, _, ok := runtime.Caller(0)
			if ok && filepath.IsAbs(file) {
				data, err = store.ReadDetails(filepath.Join(filepath.Dir(file), "..", "toolbox-plugins", "store", "details"), item)
			}
		}
		if data.ID == "" {
			data, err = manager.Details(ctx, item)
		}
		if err != nil {
			log.Printf("读取插件 %s 详情：%v", item.ID, err)
		}
		a.win.Update(func() {
			if !a.quitting && a.details == d {
				d.data = data
				d.loading = false
			}
		})
	}()
}

func (a *app) detailsModal(c *ui.Context) {
	d := a.details
	if d == nil {
		return
	}
	p := d.item
	open := true
	_, h := c.Size()
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(516).Gap(16).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if d.local {
					iconTile(c, "folder", 32, 8, colAccentSoft, colAccentStr)
				} else {
					a.storePluginIcon(c, &a.storePage, p)
				}
				ui.Text(c, p.Name).Bold().FontSize(18).MaxLines(1).MinWidth(0)
				origin := "官方"
				if d.local {
					origin = "本地"
				}
				pill(c, origin, colAccentSoft, colAccentStr)
				ui.Spacer(c)
				if d.loading {
					ui.Spinner(c)
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				for i, label := range []string{"插件介绍", "版本记录"} {
					b := ghostBtn(c, label).Height(32).Padding(0, 12)
					if d.history == (i == 1) {
						b.Background(colAccentSoft).TextColor(colAccentStr).Border(0, ui.Transparent)
					}
					if b.Clicked() {
						d.history = i == 1
					}
				}
			})
			ui.Scroll(c.Key(fmt.Sprintf("detail-%s-%t", p.ID, d.history))).Height(min(340, h-260)).Children(func() {
				ui.Column(c).Gap(8).Padding(0, 8, 0, 0).Children(func() {
					if d.history {
						d.versionList(c)
						return
					}
					heading := func(text string) { ui.Text(c, text).FontSize(14).Bold().Margin(8, 0, 0, 0) }
					line := func(text string) { ui.Text(c, text).FontSize(13).TextColor(colTextSoft) }
					desc := d.data.Description
					if desc == "" {
						desc = p.Description
					}
					if desc != "" {
						line(desc)
					}
					if len(d.data.Features) > 0 {
						heading("主要功能")
						for _, f := range d.data.Features {
							line("• " + f)
						}
					}
					if d.data.Usage != "" {
						heading("使用方式")
						line(d.data.Usage)
					}
					if len(p.Permissions) > 0 {
						heading("所需权限")
						line(permissionLabels(p.Permissions))
					}
					heading("插件信息")
					line("插件 ID：" + p.ID)
					if p.Author != "" {
						line("作者：" + p.Author)
					}
					if d.installed != "" {
						line("当前版本：v" + d.installed)
					}
					if !d.local {
						line("最新版本：v" + p.Version)
					}
					id := p.ID
					if d.local {
						id = "custom-" + id
					}
					kw, hk := p.Keyword, p.Hotkey
					if a.plugins[id] != nil {
						kw, hk = a.pluginKeyword(id), a.pluginHotkey(id)
					}
					if kw != "" && id != "translate" && id != "screenshot" && id != "web-search" {
						line("触发词：" + kw)
					}
					if id == "translate" {
						hk = a.settings.Hotkeys.Translate
					} else if id == "screenshot" {
						hk = a.settings.Hotkeys.Screenshot
					}
					if hk != "" {
						line("快捷键：" + formatHotkey(hk))
					}
					if p.MinHost != "" {
						line("最低宿主版本：" + p.MinHost)
					}
					if size := p.Assets[storePlatform].Size; size > 0 {
						if size >= 1000000 {
							line(fmt.Sprintf("下载大小：%.1f MB", float64(size)/1e6))
						} else {
							line(fmt.Sprintf("下载大小：%.1f KB", float64(size)/1e3))
						}
					}
				})
			})
			ui.Row(c).Justify(ui.End).Children(func() {
				if secondaryBtn(c, "关闭").Label("关闭详情").Clicked() {
					open = false
				}
			})
		})
	})
	if !open {
		a.details = nil
	}
}

func (d *pluginDetails) versionList(c *ui.Context) {
	versions := slices.Clone(d.data.Versions)
	for _, v := range []string{d.item.Version, d.installed} {
		if v != "" && !slices.ContainsFunc(versions, func(n store.VersionNote) bool { return n.Version == v }) {
			note := store.VersionNote{Version: v}
			if v == d.item.Version {
				note.ReleaseNotes = d.item.ReleaseNotes
			}
			versions = append(versions, note)
		}
	}
	slices.SortFunc(versions, func(a, b store.VersionNote) int {
		if store.Newer(a.Version, b.Version) {
			return -1
		}
		if store.Newer(b.Version, a.Version) {
			return 1
		}
		return 0
	})
	for i, n := range versions {
		if i > 0 {
			ui.Box(c).Height(1).Background(colLine).Margin(8, 0)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "v"+n.Version).Bold().FontSize(15)
			if !d.local && n.Version == d.item.Version {
				pill(c, "最新", colAccentSoft, colAccentStr)
			}
			if n.Version == d.installed {
				pill(c, "当前安装", colBgSoft, colTextSoft)
			}
			ui.Spacer(c)
			ui.Text(c, n.Date).FontSize(12).TextColor(colTextMuted)
		})
		if n.ReleaseNotes != "" {
			versionText(c, n.ReleaseNotes)
		} else if !d.loading {
			ui.Text(c, "暂无更新说明").FontSize(13).TextColor(colTextMuted)
		}
	}
}
