package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"toolbox/internal/plugin"
)

// 只保存目录和调试目标；重启后必须重新确认。
type debugProject struct {
	Dir, ID, Name string
	Official      bool
	manifest      sdk.Manifest
	cancel        context.CancelFunc
	retry         chan struct{}
	status        string
	revision      int
	stopping      bool
}

func (p *debugProject) key() string {
	if p.Official {
		return p.ID
	}
	return "custom-" + p.ID
}
func (a *app) debugging(id string) bool { p := a.projects[id]; return p != nil && p.cancel != nil }
func readProjects(base string) (map[string]*debugProject, error) {
	projects := map[string]*debugProject{}
	data, err := os.ReadFile(filepath.Join(base, "projects.json"))
	if errors.Is(err, os.ErrNotExist) {
		return projects, nil
	}
	if err != nil {
		return projects, err
	}
	var list []debugProject
	if err = json.Unmarshal(data, &list); err != nil {
		return projects, err
	}
	for _, p := range list {
		projects[p.key()] = &p
	}
	return projects, nil
}
func (a *app) saveProjects() {
	data, err := json.Marshal(slices.Collect(maps.Values(a.projects)))
	path := filepath.Join(filepath.Dir(a.configPath), "projects.json")
	if err == nil {
		err = os.WriteFile(path+".tmp", data, 0600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		a.custom.projectMessage = err.Error()
	}
}
func (a *app) pickProject(dir string, official bool) {
	if a.storeBusy != "" {
		return
	}
	a.storeBusy = ":project"
	a.custom.projectMessage = ""
	go func() {
		var err error
		if dir == "" {
			var paths []string
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择插件项目目录", Directory: true})
			if len(paths) > 0 {
				dir = paths[0]
			}
		}
		var m sdk.Manifest
		if err == nil && dir != "" {
			dir, err = filepath.EvalSymlinks(dir)
			if err == nil {
				m, err = plugin.Project(dir)
			}
		}
		a.win.Update(func() {
			a.storeBusy = ""
			if err != nil {
				a.custom.projectMessage = err.Error()
				return
			}
			if dir != "" && !a.quitting {
				a.projectPrompt = &debugProject{Dir: dir, ID: m.ID, Name: m.Name, manifest: m, Official: m.Type != "" || official}
			}
		})
	}()
}

func (a *app) projectModal(c *ui.Context, p *debugProject) {
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(440).Gap(8).Children(func() {
			ui.Text(c, "调试项目 · "+p.Name).Bold().FontSize(18)
			ui.Text(c, p.Dir).MaxLines(3).FontSize(12)
			ui.Text(c, "插件 ID  "+p.ID+"    声明权限  "+permissionLabels(p.manifest.Permissions)).MaxLines(3).FontSize(13)
			known := nativeTool(p.ID) || a.storePage.installed[p.ID].Current.ID != "" || slices.Contains([]string{"fork", "vscode", "trae", "web-search", "file-diff", "ai-chat", "ai-supplier"}, p.ID)
			for _, item := range a.storePage.catalog.Plugins {
				if item.ID == p.ID {
					known = true
				}
			}
			if known && p.manifest.Type == "" {
				ui.Row(c).Gap(8).Children(func() {
					ui.Switch(c, &p.Official).Label("调试官方插件")
					ui.Text(c, "调试官方插件（临时接管原入口）")
				})
			}
			id := p.key()
			if p.Official {
				detail := "停止后撤下临时入口"
				if version := a.storePage.installed[id].Current.Version; version != "" {
					detail = "停止后恢复商店版 v" + version
				}
				ui.Text(c, detail+"。同名项目不代表官方来源。").FontSize(13)
				if id == "ai-supplier" {
					ui.Text(c, "该项目可接收 AI 翻译原文。调试版使用独立的供应商配置。").TextColor(colDanger)
				}
				if id == "translate" {
					ui.Text(c, "该项目将收到选中文本和已配置翻译服务的凭据。").TextColor(colDanger)
				}
			} else if item, ok := a.custom.items[id]; ok {
				ui.Text(c, "停止后恢复已安装版本 v"+item.Version)
			}
			ui.Text(c, "项目以当前用户权限运行，没有系统沙箱。保存源码会自动构建并运行新程序，请仅选择可信项目。").FontSize(13).TextColor(colDanger)
			reason := ""
			if !nativeTool(id) && p.manifest.Type == "" {
				m := p.manifest
				m.ID = id
				reason = a.pluginKeywordConflict(id, pluginKeywordFor(a.settings, m))
			}
			for _, q := range a.projects {
				if q.Dir == p.Dir && q.key() != id && (q.cancel != nil || q.ID != p.ID) {
					reason = "请先停止该目录的调试或移除不同 ID 的原项目"
				}
			}
			if old := a.projects[id]; old != nil && (old.cancel != nil || old.Dir != p.Dir) {
				reason = "请先停止或移除已关联的同 ID 项目"
			}
			if !p.Official && a.storePage.installed[id].Current.ID != "" {
				reason = "注册标识已被商店插件占用"
			}
			if p.Official && (!known || strings.HasPrefix(id, "custom-")) {
				reason = "请选择有效的官方插件目标"
			}
			if reason != "" {
				ui.Text(c, reason).TextColor(colDanger).FontSize(13)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if secondaryBtn(c, "取消").Clicked() {
					open = false
				}
				if primaryBtn(c, "信任并开始调试").Disabled(reason != "" || a.storeBusy != "").Clicked() {
					open = false
					a.startProject(p)
				}
			})
		})
	})
	if !open {
		a.projectPrompt = nil
	}
}

func (a *app) startProject(p *debugProject) {
	ctx, cancel := context.WithCancel(a.storePage.ctx)
	p.cancel = cancel
	p.retry = make(chan struct{}, 1)
	p.status = "准备编译"
	id := p.key()
	// 确认后才替换同一目录的旧目标，取消弹窗时保留原记录。
	for key, old := range a.projects {
		if old.Dir == p.Dir && old.ID == p.ID && old.cancel == nil && key != id {
			delete(a.projects, key)
		}
	}
	a.projects[id] = p
	a.saveProjects()
	publish := func(status string, m *sdk.Manifest) {
		a.win.Update(func() {
			if ctx.Err() != nil || p.stopping || a.quitting {
				return
			}
			p.revision++
			p.status = status
			if m != nil {
				m.ID = id
				if !nativeTool(id) && m.Type == "" {
					if reason := a.pluginKeywordConflict(id, pluginKeywordFor(a.settings, *m)); reason != "" {
						p.status = reason
						return
					}
				}
				a.switchProject(p, p.revision, m)
			}
		})
	}
	go func() {
		if err := plugin.Develop(ctx, p.Dir, p.manifest, p.retry, publish); err != nil {
			a.win.Update(func() {
				if ctx.Err() == nil && !p.stopping {
					a.custom.projectMessage = err.Error()
					a.stopProject(p)
				}
			})
		}
	}()
}
func (a *app) stopProject(p *debugProject) {
	p.stopping = true
	p.revision++
	p.status = "正在停止"
	a.switchProject(p, p.revision, nil)
}

func (a *app) switchProject(p *debugProject, rev int, m *sdk.Manifest) {
	if a.quitting || p.cancel == nil || rev != p.revision {
		return
	}
	id := p.key()
	old := a.plugins[id]
	later := func() {
		time.AfterFunc(600*time.Millisecond, func() { a.win.Update(func() { a.switchProject(p, rev, m) }) })
	}
	if a.storeBusy != "" || old != nil && old.pending > 0 {
		later()
		return
	}
	apply := func() {
		a.devManifests = slices.DeleteFunc(a.devManifests, func(d sdk.Manifest) bool { return d.ID == id })
		if m != nil {
			a.devManifests = append(a.devManifests, *m)
			p.status = "监听中 · " + time.Now().Format("15:04:05")
		} else {
			p.cancel()
			p.cancel = nil
			p.stopping = false
			p.status = ""
		}
		a.syncPlugins()
		if old != nil && old.process.Development && old.manifest.Type == "" && old.manifest.Entry != "" && m != nil {
			// 仅清理宿主生成的上一次构建，避免长期监听堆积程序文件。
			path := old.manifest.Entry
			if filepath.Dir(path) == filepath.Dir(m.Entry) {
				go func() {
					old.process.Close()
					if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
						log.Printf("清理旧构建失败：%v", err)
					}
				}()
			}
		}
	}
	if old == nil || old.manifest.Type != "" || !old.process.Running() {
		apply()
		return
	}
	calls := old.calls
	// 不用带超时强杀的普通调用来探测活动窗口，尤其要保护截图贴图。
	go func() {
		r, err := old.process.Call(old.ctx, sdk.Command{Action: "status"})
		a.win.Update(func() {
			if a.quitting || p.cancel == nil || rev != p.revision {
				return
			}
			if err != nil {
				p.status = "状态检查失败：" + err.Error()
				later()
				return
			}
			if r.Visible || r.Busy || calls != old.calls || old.pending > 0 || a.plugins[id] != old || a.storeBusy != "" {
				p.status = "等待窗口、贴图或任务结束"
				later()
				return
			}
			apply()
		})
	}()
}

func (a *app) projectRows(c *ui.Context, busy bool) {
	for _, id := range slices.Sorted(maps.Keys(a.projects)) {
		p := a.projects[id]
		ui.Column(c.Key("project-"+id)).Gap(8).Padding(16).Background(colCard).Radius(16).Border(1, colLine).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.Name).Bold().MaxLines(1).MinWidth(0)
				if p.Official {
					pill(c, "官方插件调试", colAccentSoft, colAccentStr)
				} else if p.ID == aiSupplierID || p.ID == "translate" {
					pill(c, "自定义插件调试", colBgSoft, colTextSoft)
				}

				ui.Spacer(c)
				if ghostBtn(c, "打开目录").Clicked() {
					if err := mygo.Shell.OpenPath(p.Dir); err != nil {
						a.custom.projectMessage = err.Error()
					}
				}
				if p.cancel == nil {
					if !p.Official && (p.ID == aiSupplierID || p.ID == "translate") {
						if ghostBtn(c, "调试官方插件").Label("调试官方插件 " + p.Name).Disabled(busy).Clicked() {
							a.pickProject(p.Dir, true)
						}
					}
					if ghostBtn(c, "开始调试").Disabled(busy).Clicked() {
						a.pickProject(p.Dir, p.Official)
					}

					if ghostBtn(c, "移除项目").Disabled(busy).Clicked() {
						delete(a.projects, id)
						a.saveProjects()
						return
					}
				} else {
					if ghostBtn(c, "重新编译").Disabled(p.stopping).Clicked() {
						select {
						case p.retry <- struct{}{}:
						default:
						}
					}
					if ghostBtn(c, "停止调试").Disabled(p.stopping).Clicked() {
						a.stopProject(p)
					}
				}
			})
			ui.Text(c, p.Dir).FontSize(12).TextColor(colTextMuted).MaxLines(1).Tooltip(p.Dir)
			status := p.status
			if status == "" {
				status = "已停止"
			}
			if active := a.plugins[id]; active != nil && active.process.Development {
				status = "开发版生效中 · " + status
			}
			ui.Text(c, status).FontSize(13).MaxLines(4).Tooltip(status)
		})
	}
}
