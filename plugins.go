package main

import (
	"context"
	"io"
	"log"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
	"toolbox/internal/plugin"
)

type devPlugin struct {
	calls    uint64
	manifest sdk.Manifest
	process  plugin.Process
	ctx      context.Context
	stop     context.CancelFunc

	pending int
	icon    *ui.SVG
}

func (a *app) initPlugins() {
	if a.configPath == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopPlugins = cancel
	a.storePage.ctx = ctx
	a.initStore()
}

// 主线程替换命令表。仅重载发生变化的插件，未调用的插件不启动。
func (a *app) applyPlugins(ctx context.Context, list []sdk.Manifest) {
	old := a.plugins
	a.plugins = make(map[string]*devPlugin)
	a.pluginCommands = nil
	changed := false
	for _, m := range list {
		keyword := pluginKeywordFor(a.settings, m)
		project := m.ID == "vscode" || m.ID == "trae" || m.ID == "fork"

		custom := a.custom.items[m.ID]
		isCustom := custom.Dir != "" && m.Entry == custom.Runtime().Entry || a.debugging(m.ID) && strings.HasPrefix(m.ID, "custom-")
		// 自定义插件允许同名，冲突时只注册用户选择的触发词。
		conflict := !project && a.imageCompressCommandConflict(keyword) != "" || keyword != "" && strings.EqualFold(keyword, a.imageCompressCommand()) || keyword != "" && !isCustom && a.isBuiltinCommand(m.Name)
		if a.plugins[m.ID] != nil || (m.Type == "" && !nativeTool(m.ID) && conflict) {
			log.Printf("开发插件 %s 标识或触发词冲突", m.ID)
			continue
		}
		p := old[m.ID]
		if p == nil || !reflect.DeepEqual(p.manifest, m) {
			child, stop := context.WithCancel(ctx)
			p = &devPlugin{manifest: m, process: plugin.Process{RecycleIdle: m.Capabilities.Search, ID: m.ID, Path: m.Entry, Development: slices.ContainsFunc(a.devManifests, func(d sdk.Manifest) bool { return d.ID == m.ID })}, ctx: child, stop: stop}
			if a.logs != nil {
				p.process.DebugLog = p.process.Development
				p.process.TemporaryDebug = a.logs.debugging
				temporary := !p.process.Development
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
		if keyword == "" {
			names = names[1:]
		} else if isCustom && (a.imageCompressCommandConflict(names[1]) != "" || strings.EqualFold(names[1], a.imageCompressCommand())) {
			names = names[:1]
		}
		a.pluginCommands = append(a.pluginCommands, builtinCommand{
			ID: builtinCommandID("plugin-" + m.ID), AcceptsText: m.AcceptsText || m.Capabilities.AcceptsText || m.Capabilities.Search, Names: names, Title: m.Name, Desc: m.Description, Icon: "launcher", Tool: "plugin-" + m.ID,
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
			prev.stop()
			go prev.process.Close()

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

	if p.manifest.Capabilities.Search && p.manifest.Capabilities.Settings {
		a.pluginAction(p, "settings")
		return
	}
	a.callPlugin(p, sdk.Command{Action: "open", Light: a.settings.LightTheme, Args: args})
}

func (a *app) callPlugin(p *devPlugin, cmd sdk.Command) {
	if a.storeBusy == p.manifest.ID && a.isCustom(p.manifest.ID) {
		return
	}
	p.calls++
	p.pending++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		reply, err := p.process.Call(ctx, cmd)
		a.win.Update(func() {
			p.pending--
			if a.plugins[p.manifest.ID] != p || p.ctx.Err() != nil {
				return
			}
			if err == nil && p.manifest.ID == "web-search" && p.manifest.Capabilities.Search && (cmd.Action == "settings" || cmd.Action == "status" || cmd.Action == "execute") {
				if !slices.Equal(a.settings.WebAliases, reply.Aliases) {
					a.settings.WebAliases = append([]string{}, reply.Aliases...)
					if err := a.persist(); err != nil {
						a.notify(err.Error())
					}
				}
				if reply.Visible {
					time.AfterFunc(time.Second, func() {
						a.win.Update(func() {
							if a.plugins["web-search"] == p && !a.quitting && a.storeBusy != "web-search" {
								a.callPlugin(p, sdk.Command{Action: "status"})
							}
						})
					})
				}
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
	if sw := a.pluginSwitch(id); sw != nil {
		*sw = on
	} else if on {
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
	if kw, ok := s.PluginKeywords[m.ID]; ok {
		return strings.TrimSpace(kw)
	}
	if m.Capabilities.Search {
		var legacy string
		switch m.ID {
		case "vscode":
			legacy = s.LauncherVSCodeCommand
		case "fork":
			legacy = s.LauncherForkCommand
		case "trae":
			legacy = s.LauncherTraeCommand
		}
		if strings.TrimSpace(legacy) != "" {
			return strings.TrimSpace(legacy)
		}
	}
	return m.Keyword
}

// pluginKeyword 返回插件当前生效的启动器触发词。
func (a *app) pluginKeyword(id string) string {
	if p := a.plugins[id]; p != nil && p.manifest.Capabilities.Search {
		return pluginKeywordFor(a.settings, p.manifest)
	}
	switch id {
	case "image-compress":
		return a.imageCompressCommand()
	case "vscode":
		return a.vscodeCommand()
	case "trae":
		return a.traeCommand()
	case "fork":
		return a.forkCommand()
	}
	if p := a.plugins[id]; p != nil {
		return pluginKeywordFor(a.settings, p.manifest)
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
	if keyword == "" {
		return ""
	}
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
	for _, other := range []string{"image-compress", "vscode", "trae", "fork"} {
		if id != other && strings.EqualFold(keyword, a.pluginKeyword(other)) {
			return "“" + keyword + "”已被其他功能触发词占用"
		}
	}
	if p := a.plugins["web-search"]; p != nil && p.manifest.Capabilities.Search {
		for _, alias := range a.searchAliases() {
			if strings.EqualFold(alias, keyword) {
				return "触发词已被网页搜索占用"
			}
		}
		return ""
	}
	for _, eng := range a.settings.LauncherWebSearchEngines {
		if strings.EqualFold(strings.TrimSpace(eng.Command), keyword) {
			return "“" + keyword + "”已被网页搜索触发词占用"
		}
	}
	return ""
}

// setPluginKeyword 保存插件的触发词覆盖并重建命令表；空串表示只保留名称搜索。
func (a *app) setPluginKeyword(id, keyword string) bool {
	a.keywordEdited = false
	p := a.plugins[id]
	if p == nil {
		return false
	}
	keyword = strings.TrimSpace(keyword)
	a.pluginKeywordDraft = keyword
	if keyword == a.pluginKeyword(id) {
		return true
	}
	if reason := a.pluginKeywordConflict(id, keyword); reason != "" {
		a.toast(reason)
		a.pluginKeywordDraft = a.pluginKeyword(id)
		return false
	}
	// 专用工具的旧配置仍作为非空值来源，空值标记与通用插件一致。
	switch id {
	case "vscode":
		a.settings.LauncherVSCodeCommand = keyword
	case "trae":
		a.settings.LauncherTraeCommand = keyword
	case "fork":
		a.settings.LauncherForkCommand = keyword
	case "image-compress":
		a.settings.ImageCompress.Command = keyword
	}
	if keyword != "" && (keyword == p.manifest.Keyword || p.manifest.Type == "project" || id == "image-compress") {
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
	if a.launcher != nil {
		a.launcher.sourcesChanged()
	}
	if keyword == "" {
		a.toast("触发词已清除")
	} else {
		a.toast("触发词已更新：" + keyword)
	}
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
