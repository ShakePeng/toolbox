package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
)

func TestDevPluginCommands(t *testing.T) {
	a := newTestApp()
	ctx := t.Context()
	a.settings.LauncherWebSearchEngines = []LauncherSearchEngine{{ID: "web", Command: "find"}}
	var list []sdk.Manifest
	for _, kw := range []string{"example", "EXAMPLE", "settings", "code", "tiny", "find"} {
		list = append(list, sdk.Manifest{ID: "plugin-" + kw, Keyword: kw})
	}
	list = append(list, sdk.Manifest{ID: "file-diff", Name: "文件对比", Keyword: "diff"})
	a.applyPlugins(ctx, list)
	if len(a.plugins) != 2 || len(a.pluginCommands) != 2 {
		t.Fatalf("冲突未拦截：%v", a.plugins)
	}
	cmd, arg, ok := a.matchBuiltinCommand("example 你好")
	if !ok || arg != "你好" || cmd.ID != "plugin-plugin-example" {
		t.Fatal("插件命令匹配失败")
	}
	if a.webSearchCommandConflict("web", "example") == "" || a.projectCommandConflict("example") == "" {
		t.Fatal("插件触发词未保留")
	}
	old := a.plugins["file-diff"]
	a.applyPlugins(ctx, list)
	if a.plugins["file-diff"] != old || old.process.Running() {
		t.Fatal("重复扫描时不应重启插件")
	}
	a.applyPlugins(ctx, nil)
	if _, ok := a.lookupBuiltinCommand(cmd.ID); ok {
		t.Fatal("卸载后仍可调用")
	}
	if _, _, ok := a.matchBuiltinCommand("diff"); ok {
		t.Fatal("卸载后仍能匹配 diff")
	}
}

func TestDevDiffLauncher(t *testing.T) {
	path := os.Getenv("TOOLBOX_TEST_DIFF")
	if path == "" {
		t.Skip("未指定真实插件")
	}
	a := newTestApp()
	a.applyPlugins(t.Context(), []sdk.Manifest{{ID: "file-diff", Name: "文件对比", Keyword: "diff", Entry: path}})
	p := a.plugins["file-diff"]
	defer p.process.Close()
	cmd, _, ok := a.matchBuiltinCommand("文件对比")
	if !ok || cmd.Run(&launcherSession{app: a}, "") != nil {
		t.Fatal("文件对比入口不可用")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	for !p.process.Running() && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	r, err := p.process.Call(ctx, sdk.Command{Action: "theme", Light: true})
	if err != nil || !r.Light {
		t.Fatalf("文件对比未由插件接管 %+v %v", r, err)
	}
}

func registerDiff(t *testing.T, a *app) {
	a.applyPlugins(t.Context(), append(sourceManifests(), sdk.Manifest{ID: "ai-chat", Name: "AI 快问", Keyword: "chat", AcceptsText: true}, sdk.Manifest{ID: "file-diff", Name: "文件对比", Keyword: "diff"}))
}

func sourceManifests() []sdk.Manifest {
	return []sdk.Manifest{
		{ID: "image-compress", Name: "图片压缩", Keyword: "tiny"}, {ID: "translate", Name: "划词翻译", Keyword: "translate"},
		{ID: "screenshot", Name: "截图标注", Keyword: "screenshot"},
		{ID: "vscode", Type: "project", Label: "VS Code", Name: "VS Code 快速打开", Keyword: "code"},
		{ID: "trae", Type: "project", Label: "Trae", Name: "Trae 快速打开", Keyword: "trae"},
		{ID: "fork", Type: "project", Label: "Fork", Name: "Fork 快速打开", Keyword: "fork", GitOnly: true},
		{ID: "web-search", Type: "search", Name: "网页搜索", Keyword: "web", Presets: []sdk.SearchPreset{
			{ID: "baidu", Name: "百度", Command: "bd", URL: "https://example.com/b?q=%s"},
			{ID: "google", Name: "Google", Command: "gg", URL: "https://example.com/g?q=%s"}}},
	}
}

func newSourceTestApp() *app {
	a := newTestApp()
	a.applyPlugins(context.Background(), sourceManifests())
	return a
}

func TestLightPluginLifecycle(t *testing.T) {
	a := newTestApp()
	a.settings.LauncherVSCodeEnabled = true
	a.settings.LauncherForkEnabled = true
	a.settings.LauncherTraeEnabled = true
	a.settings.LauncherVSCodeCommand = "edit"
	a.settings.LauncherVSCodeFolders = []string{"/projects"}
	a.settings.LauncherWebSearchEnabled = true
	a.settings.LauncherWebSearchEngines = []LauncherSearchEngine{{ID: "custom", Command: "find", URL: "https://example.org/?q=%s"}}
	s := &launcherSession{app: a, query: "find test"}
	list := append(sourceManifests(), sdk.Manifest{ID: "ai-chat", Name: "AI 快问", Keyword: "chat", AcceptsText: true})
	for _, installed := range []bool{false, true, false, true} {
		if installed {
			a.applyPlugins(t.Context(), list)
		} else {
			a.applyPlugins(t.Context(), nil)
		}
		if _, _, ok := s.webSearchQuery(); ok != installed {
			t.Fatal("网页搜索注册错误")
		}
		if cmd, arg, ok := a.matchBuiltinCommand("CHAT hello"); ok != installed || ok && (arg != "hello" || cmd.ID != "plugin-ai-chat") {
			t.Fatal("对话命令注册错误")
		}
		if _, _, ok := a.matchBuiltinCommand("cha private"); ok {
			t.Fatal("带参数时只能完整匹配")
		}
		src := a.projectSources()
		if installed {
			if len(src) != 3 || src[0].prefix != "edit" || src[0].folders[0] != "/projects" || !src[1].gitOnly || src[2].gitOnly {
				t.Fatal(src)
			}
		} else if len(src) != 0 {
			t.Fatal("卸载后仍有项目源")
		}
	}
}

func TestNativeToolRegistration(t *testing.T) {
	a := newTestApp()
	s := &launcherSession{app: a, query: "tiny"}
	for _, installed := range []bool{false, true, false} {
		var list []sdk.Manifest
		if installed {
			list = []sdk.Manifest{{ID: "translate", Name: "划词翻译", Keyword: "translate"}, {ID: "image-compress", Name: "图片压缩", Keyword: "tiny"}, {ID: "screenshot", Name: "截图标注", Keyword: "screenshot"}}
		}
		a.applyPlugins(t.Context(), list)
		if len(a.pluginCommands) != 0 || (a.plugins["translate"] != nil) != installed || (a.plugins["screenshot"] != nil) != installed || (len(s.launcherActions()) == 1) != installed {
			t.Fatalf("插件注册状态异常 %v", installed)
		}
		if !a.settings.ScreenshotEnabled || !a.settings.TranslationEnabled || !a.settings.ImageCompress.Enabled {
			t.Fatal("卸载不应清除已有设置")
		}
	}
}

// 功能中心为每个插件提供启用开关，停用后启动器不再匹配该插件命令。
func TestPluginEnabledToggle(t *testing.T) {
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	registerDiff(t, a)
	if !a.pluginEnabled("file-diff") {
		t.Fatal("通用插件默认应启用")
	}
	if _, _, ok := a.matchBuiltinCommand("diff"); !ok {
		t.Fatal("启用时应能匹配插件命令")
	}
	a.setPluginEnabled("file-diff", false)
	if a.pluginEnabled("file-diff") {
		t.Fatal("停用未生效")
	}
	if on, ok := a.settings.PluginEnabled["file-diff"]; !ok || on {
		t.Fatal("配置应记录停用状态")
	}
	if _, _, ok := a.matchBuiltinCommand("diff"); ok {
		t.Fatal("停用后不应匹配插件命令")
	}
	for _, hint := range a.launcherHints().triggers {
		if hint.id == "plugin-file-diff" {
			t.Fatal("停用后不应出现在启动器提示")
		}
	}
	cfg, err := loadConfig(a.configPath)
	if err != nil || cfg.Settings.PluginEnabled["file-diff"] {
		t.Fatal("停用状态未保存", err)
	}
	a.setPluginEnabled("file-diff", true)
	if !a.pluginEnabled("file-diff") {
		t.Fatal("重新启用未生效")
	}
	if _, ok := a.settings.PluginEnabled["file-diff"]; ok {
		t.Fatal("启用后不应保留停用记录")
	}
	if _, _, ok := a.matchBuiltinCommand("diff"); !ok {
		t.Fatal("重新启用后应能匹配")
	}
}

// 插件自带的触发词和快捷键可在功能中心修改，并持久化到宿主配置。
func TestPluginKeywordAndHotkey(t *testing.T) {
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.storePage.ctx = t.Context()
	a.devManifests = append(sourceManifests(),
		sdk.Manifest{ID: "ai-chat", Name: "AI 快问", Keyword: "chat", AcceptsText: true},
		sdk.Manifest{ID: "file-diff", Name: "文件对比", Keyword: "diff", Hotkey: "Alt+Shift+D"})
	a.syncPlugins()
	if got := a.pluginKeyword("file-diff"); got != "diff" {
		t.Fatalf("默认触发词应来自清单，实际 %q", got)
	}
	if got := a.pluginHotkey("file-diff"); got != "Alt+Shift+D" {
		t.Fatalf("默认快捷键应来自清单，实际 %q", got)
	}
	if a.pluginKeywordConflict("file-diff", "code") == "" {
		t.Fatal("与快速打开触发词冲突应被拦截")
	}
	if a.pluginKeywordConflict("file-diff", "chat") == "" {
		t.Fatal("与其他插件触发词冲突应被拦截")
	}
	if a.pluginKeywordConflict("file-diff", "z") == "" {
		t.Fatal("过短触发词应被拦截")
	}
	if reason := a.pluginKeywordConflict("file-diff", "zdiff"); reason != "" {
		t.Fatalf("正常触发词不应报冲突：%q", reason)
	}
	if !a.setPluginKeyword("file-diff", "zdiff") {
		t.Fatal("修改触发词失败")
	}
	if _, _, ok := a.matchBuiltinCommand("zdiff"); !ok {
		t.Fatal("新触发词应能匹配插件命令")
	}
	if _, _, ok := a.matchBuiltinCommand("diff"); ok {
		t.Fatal("旧触发词不应再匹配")
	}
	cfg, err := loadConfig(a.configPath)
	if err != nil || cfg.Settings.PluginKeywords["file-diff"] != "zdiff" {
		t.Fatalf("触发词覆盖未保存：%v %+v", err, cfg.Settings.PluginKeywords)
	}
	if !a.setPluginKeyword("file-diff", "") || a.pluginKeyword("file-diff") != "" {
		t.Fatal("清空后不应回退")
	}
	if _, _, ok := a.matchBuiltinCommand("文件对比"); !ok {
		t.Fatal("清空后仍可按名称搜索")
	}
	if _, _, ok := a.matchBuiltinCommand("zdiff"); ok {
		t.Fatal("已清空的触发词仍生效")
	}
	if !a.setPluginKeyword("file-diff", "diff") {
		t.Fatal("恢复失败")
	}
	if _, ok := a.settings.PluginKeywords["file-diff"]; ok {
		t.Fatal("恢复默认后不应保留覆盖记录")
	}
	a.setHotkey("plugin-file-diff", "Alt+Shift+Z")
	if a.currentHotkey("plugin-file-diff") != "Alt+Shift+Z" {
		t.Fatal("插件快捷键覆盖未生效")
	}
	a.setHotkey("translate", "Alt+Shift+Z")
	if label, ok := a.findHotkeyConflict("plugin-file-diff"); !ok || label != "划词翻译" {
		t.Fatalf("快捷键冲突检测异常：%q %v", label, ok)
	}
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadConfig(a.configPath)
	if err != nil || cfg.Settings.PluginHotkeys["file-diff"] != "Alt+Shift+Z" {
		t.Fatalf("快捷键覆盖未保存：%v %+v", err, cfg.Settings.PluginHotkeys)
	}
	a.setHotkey("plugin-file-diff", "")
	if a.pluginHotkey("file-diff") != "" {
		t.Fatal("清除快捷键应覆盖清单默认值")
	}
}

func TestClearKeywords(t *testing.T) {
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.storePage.ctx = t.Context()
	a.devManifests = append(sourceManifests(), sdk.Manifest{ID: "file-diff", Name: "文件对比", Keyword: "diff"}, sdk.Manifest{ID: "custom-test", Name: "本地示例", Keyword: "test"})
	a.syncPlugins()
	a.settings.LauncherVSCodeEnabled = true
	a.settings.LauncherTraeEnabled = true
	a.settings.LauncherForkEnabled = true
	for _, id := range []string{"vscode", "trae", "fork", "image-compress", "custom-test", "file-diff"} {
		if !a.setPluginKeyword(id, "") || a.pluginKeyword(id) != "" {
			t.Fatalf("未清空 %s", id)
		}
	}
	cfg, err := loadConfig(a.configPath)
	if err != nil {
		t.Fatal(err)
	}
	a.settings = cfg.Settings
	if len(a.launcherHints().triggers) != 0 {
		t.Fatal(a.launcherHints().triggers)
	}
	for _, q := range []string{"文件对比", "本地示例", "图片压缩", "VS Code 快速打开", "Trae", "Fork"} {
		s := &launcherSession{app: a, query: q}
		if len(s.launcherActions()) == 0 {
			t.Fatal("名称无法匹配", q)
		}
	}
	if !a.setPluginKeyword("custom-test", "tiny") {
		t.Fatal("清除后应释放触发词")
	}
	if a.setPluginKeyword("image-compress", "tiny") {
		t.Fatal("不应覆盖新占用")
	}
}
func TestKeywordEdit(t *testing.T) {
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.storePage.ctx = t.Context()
	a.devManifests = []sdk.Manifest{{ID: "file-diff", Name: "文件对比", Keyword: "diff"}}
	a.syncPlugins()
	a.openFeatureModal("plugin-file-diff")
	tt := ui.NewTester(a.view, 980, 720)
	if e := tt.Click("文件对比触发词"); e != nil {
		t.Fatal(e)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.pluginKeywordDraft != "" {
		t.Fatal(a.pluginKeywordDraft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.pluginKeyword("file-diff") != "" {
		t.Fatal("回车未清除")
	}
	if e := tt.Click("恢复默认触发词"); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	if a.pluginKeyword("file-diff") != "diff" {
		t.Fatal("恢复失败")
	}
	if e := tt.Click("文件对比触发词"); e != nil {
		t.Fatal(e)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("zz")
	tt.Frame()
	if a.pluginKeyword("file-diff") != "diff" {
		t.Fatal("编辑中不应立即保存")
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.pluginKeyword("file-diff") != "zz" {
		t.Fatal("失焦未保存", a.pluginKeywordDraft)
	}
	if e := tt.Click("清除触发词"); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	if a.pluginKeyword("file-diff") != "" {
		t.Fatal("清除按钮未生效")
	}
}

func TestAISupplierLifecycle(t *testing.T) {
	a := newTestApp()
	a.settings.HasCompletedOnboarding = true
	if a.sectionVisible("ai") || a.isBuiltinCommand("ai") {
		t.Fatal("未安装时不应有供应商入口")
	}
	m := sdk.Manifest{ID: aiSupplierID, Keyword: "ai", Name: "AI 供应商", Category: "ai"}
	a.applyPlugins(t.Context(), []sdk.Manifest{m})
	cmd, _, ok := a.matchBuiltinCommand("ai")
	if !ok || cmd.ID != "plugin-ai-supplier" {
		t.Fatal("未注册 AI 供应商命令")
	}
	tt := ui.NewTester(a.view, 980, 740)
	if err := tt.Click("AI 供应商设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("管理供应商") {
		t.Fatal(tt.Texts())
	}
	a.settings.PluginEnabled = map[string]bool{aiSupplierID: false}
	if _, _, ok := a.matchBuiltinCommand("ai"); ok {
		t.Fatal("停用后应移除入口")
	}
	a.applyPlugins(t.Context(), nil)
	if a.featureModal != "" || a.isBuiltinCommand("ai") {
		t.Fatal("卸载后应关闭弹窗并移除命令")
	}
}
