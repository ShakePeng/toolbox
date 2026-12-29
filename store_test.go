package main

import (
	"context"
	"github.com/ShakePeng/toolbox-plugins/sdk"
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"toolbox/internal/store"
)

func TestStoreRefreshDelay(t *testing.T) {
	if storeRefreshDelay(time.Time{}) != 0 || storeRefreshDelay(time.Now().Add(-13*time.Hour)) != 0 {
		t.Fatal("无缓存或缓存过期时应立即检查")
	}
	if delay := storeRefreshDelay(time.Now().Add(-2 * time.Hour)); delay > 10*time.Hour || delay < 10*time.Hour-time.Minute {
		t.Fatal("应从上次刷新成功开始计时", delay)
	}
}

func TestStoreUpdates(t *testing.T) {
	item := store.Plugin{
		Manifest: sdk.Manifest{ID: "demo", Name: "示例", APIVersion: sdk.APIVersion},
		Version:  "1.1.0", Assets: map[string]store.Asset{storePlatform: {Entry: "demo", Size: 1000}},
	}
	view := storeView{
		manager:   store.Manager{Platform: storePlatform, Host: "3.0.0"},
		catalog:   store.Catalog{Plugins: []store.Plugin{item}},
		installed: map[string]store.State{}, query: "不匹配", filter: "image",
	}
	if view.hasUpdates() {
		t.Fatal("未安装插件不应触发更新提醒")
	}
	old := item
	old.Version = "1.0.0"
	view.installed[item.ID] = store.State{Current: old}
	if !view.hasUpdates() {
		t.Fatal("筛选结果不应影响更新提醒")
	}
	a := newTestApp()
	a.storePage = view
	tt := ui.NewTester(a.view, 900, 640)
	tt.Frame()
	nav, ok := tt.Find("插件商店")
	badge, found := tt.Find("有插件可更新")
	if !ok || !found || badge.X < nav.X+nav.W/2 || badge.Y >= nav.Y+nav.H/2 || badge.X+badge.W > nav.X+nav.W {
		t.Fatal("更新徽标应在侧栏商店入口右上角", nav, badge)
	}
	if os.Getenv("RENDER") != "" {
		f, err := os.Create(".mygo/store-update.png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	view.catalog.Plugins[0].MinHost = "4.0.0"
	if view.hasUpdates() {
		t.Fatal("不兼容的版本不应触发提醒")
	}
	view.catalog.Plugins[0] = item
	view.installed[item.ID] = store.State{Current: item}
	tt.Frame()
	if view.hasUpdates() || tt.HasText("有插件可更新") {
		t.Fatal("更新完成后应取消提醒")
	}
}

func TestCategoryOverflow(t *testing.T) {
	a := newTestApp()
	a.section = "store"
	for _, category := range sdk.Categories {
		a.storePage.catalog.Plugins = append(a.storePage.catalog.Plugins, store.Plugin{
			Manifest: sdk.Manifest{ID: category.ID, Category: category.ID, Name: "示例插件-" + category.ID, APIVersion: sdk.APIVersion},
			Version:  "0.1.0", Assets: map[string]store.Asset{storePlatform: {Size: 1000}},
		})
	}
	tt := ui.NewTester(a.view, 900, 760)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("音视频  1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("示例插件-media") || tt.HasText("示例插件-ai") {
		t.Fatal("更多分类筛选错误", tt.Texts())
	}
	all, ok := tt.Find("全部")
	for _, label := range []string{"音视频", "已安装"} {
		r, found := tt.Find(label)
		if !ok || !found || r.Y != all.Y || r.X+r.W > 900 {
			t.Fatal("分类栏应保持单行", label, r, all)
		}
	}
	wide := ui.NewTester(a.view, 1440, 760)
	wide.Frame()
	if _, overflow := wide.Find("更多"); overflow || !wide.HasText("网络") || !wide.HasText("示例插件-media") {
		t.Fatal("宽窗口应展开全部分类并保留选择", wide.Texts())
	}
}

func TestPluginStore(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := newTestApp()
		a.settings.LightTheme = light
		diff := sdk.Manifest{ID: "file-diff", Permissions: []string{"files"}, Name: "文件对比", Keyword: "diff", APIVersion: 1}
		example := sdk.Manifest{ID: "example", Permissions: []string{"files"}, Name: "插件示例", Description: "这是一段较长的插件描述，用于检查窄窗口下的截断和右侧操作区对齐", Keyword: "example", APIVersion: 1}
		fork := sdk.Manifest{ID: "fork", Type: "project", Label: "Fork", Name: "Fork 快速打开", Keyword: "fork", Hotkey: "Alt+Shift+F", APIVersion: 1}
		a.applyPlugins(t.Context(), []sdk.Manifest{diff, example})
		a.storePage.catalog.Plugins = []store.Plugin{
			{Manifest: diff, Version: "0.1.0", Assets: map[string]store.Asset{storePlatform: {Size: 4668299}}},
			{Manifest: example, Version: "0.1.0", Assets: map[string]store.Asset{storePlatform: {Size: 1000}}},
			{Manifest: fork, Version: "0.1.0", Assets: map[string]store.Asset{storePlatform: {Size: 278}}},
		}
		w, h := 1080, 760
		if light {
			w, h = 900, 640
		}
		tt := ui.NewTester(a.view, w, h)
		if err := tt.Click("插件商店"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("文件对比") || !tt.HasText("插件示例") || a.section != "store" {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("Fork 快速打开更多操作"); err != nil {
			t.Fatal(err)
		}
		if menu := tt.Menu(); !slices.Contains(menu, "触发词：fork") || !slices.Contains(menu, "快捷键："+formatHotkey(fork.Hotkey)) || slices.Contains(menu, "卸载") {
			t.Fatal("未安装插件菜单错误", menu)
		}
		tt.CloseMenu()
		tt.Frame()
		if rows, n := a.storeItems(&a.storePage); len(rows) != 3 || n != 0 {
			t.Fatal("重复条目或计数错误")
		}
		a.storePage.installed = map[string]store.State{"example": {Current: a.storePage.catalog.Plugins[1]}}
		a.applyPlugins(t.Context(), []sdk.Manifest{example})
		tt.Frame()
		snapshot := func(name string) {
			if os.Getenv("RENDER") == "" {
				return
			}
			theme := "dark"
			if light {
				theme = "light"
			}
			f, err := os.Create(".mygo/" + name + "-" + theme + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
		snapshot("store")
		if tt.HasText("网络") || tt.HasText("图片") {
			t.Fatal("空分类应隐藏")
		}
		if err := tt.Click("开发"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("文件对比") || tt.HasText("Fork 快速打开") {
			t.Fatal("商店分类结果错误", tt.Texts())
		}
		if err := tt.Click("全部"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		a.storePage.ready = true
		if err := tt.Click("插件示例更多操作"); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(tt.Menu(), "卸载") {
			t.Fatal("已安装插件缺少卸载入口", tt.Menu())
		}
		if err := tt.ChooseMenuItem("卸载"); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"卸载", "安装", "更新"} {
			name := "插件示例"
			if action == "安装" {
				name = "文件对比"
			}
			if action == "更新" {
				a.storePage.catalog.Plugins[1].Version = "0.2.0"
				a.storePage.catalog.Plugins[1].ReleaseNotes = "### 修复\n\n- 修复 macOS 打开插件时 Dock 多出应用图标的问题。\n\n### 优化\n\n- 记录抓屏、图像解码和覆盖层首次绘制的耗时，方便排查首次截图响应慢的问题。"
				a.storePage.catalog.Plugins[1].Permissions = []string{"files", "microphone"}
				tt.Frame()
			}
			if action != "卸载" {
				if err := tt.Click(action + name); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			if !tt.HasText(action+"「"+name+"」？") || a.storeBusy != "" {
				t.Fatal("确认前不应执行插件操作", tt.Texts())
			}
			if action == "卸载" {
				snapshot("store-confirm")
			}
			if action == "安装" && (!tt.HasText("文件读写") || tt.HasText("新增")) {
				t.Fatal("安装权限错误", tt.Texts())
			}
			if action == "更新" {
				snapshot("store-permissions")
				if !tt.HasText("修复") || !tt.HasText("• 修复 macOS 打开插件时 Dock 多出应用图标的问题。") {
					t.Fatal("更新说明缺失", tt.Texts())
				}
				if !tt.HasText("麦克风") || !tt.HasText("新增") || !tt.HasText("文件读写") {
					t.Fatal("更新权限错误", tt.Texts())
				}
			}
			if err := tt.Click("取消"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.storeConfirm != nil || a.storeBusy != "" {
				t.Fatal("取消后应关闭弹窗并保持空闲")
			}
		}
		tt.Frame()
		if err := tt.Click("已安装"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("文件对比") || !tt.HasText("插件示例") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("全部"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		a.storePage.query = "不存在"
		tt.Frame()
		if !tt.HasText("没有匹配的插件") {
			t.Fatal(tt.Texts())
		}
		before, ok := tt.Find("刷新插件索引")
		a.storePage.refreshing = true
		tt.Frame()
		if after, found := tt.Find("刷新中…"); !ok || !found || before != after || after.W != 34 || after.H != 34 {
			t.Fatal("刷新时应显示加载状态", tt.Texts())
		}
		a.storePage.refreshing = false
	}
}

func TestStoreDiffLifecycle(t *testing.T) {
	enableTestDevMode(t)
	if os.Getenv("TOOLBOX_STORE_LIVE") == "" {
		t.Skip("仅显式运行本机签名包验证")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, appName, "local-store")
	m := store.Manager{Dir: t.TempDir(), Local: true, Platform: storePlatform, Host: "3.0.0"}
	if err = os.Symlink(filepath.Join(source, "packages"), filepath.Join(m.Dir, "packages")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(source, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := store.Read(f)
	if err != nil {
		t.Fatal(err)
	}
	items := c.Search("file-diff", storePlatform)
	if len(items) != 1 {
		t.Fatal("缺少候选文件对比")
	}
	item := items[0]
	a := newTestApp()
	a.storePage.ctx = t.Context()
	a.storePage.manager = m
	a.storePage.catalog = c
	a.storePage.installed = map[string]store.State{}
	a.settings.HasCompletedOnboarding = true
	check := func(ok bool) {
		t.Helper()
		a.syncPlugins()
		tt := ui.NewTester(a.view, 1080, 1300)
		tt.Frame()
		if tt.HasText("文件对比") != ok {
			t.Fatal("功能中心入口错误")
		}
		for _, q := range []string{"diff", "文件对比"} {
			if _, _, found := a.matchBuiltinCommand(q); found != ok {
				t.Fatal("命令入口错误", q)
			}
		}
		hint := false
		for _, h := range a.launcherHints().triggers {
			if h.value == "diff" {
				hint = true
			}
		}
		if hint != ok {
			t.Fatal("启动器提示错误")
		}
	}
	check(false)
	state, err := m.Install(t.Context(), item, store.State{})
	if err != nil {
		t.Fatal(err)
	}
	a.storePage.installed[item.ID] = state
	check(true)
	// 同一 ID 的本地开发副本只临时接管，退出联调后恢复原商店入口。
	dev := item.Manifest
	dev.Entry = filepath.Join(m.Dir, "dev-plugins", "test")
	a.settings.LocalDebug = true
	a.devManifests = []sdk.Manifest{dev}
	check(true)
	if !a.plugins[item.ID].process.Development || len(a.pluginCommands) != 1 {
		t.Fatal("开发版接管失败")
	}
	a.settings.LocalDebug = false
	a.devManifests = nil
	check(true)
	if a.plugins[item.ID].process.Development || a.plugins[item.ID].manifest.Entry != m.Manifest(item).Entry {
		t.Fatal("退出开发模式后未恢复商店版")
	}
	p := a.plugins[item.ID]
	cmd, _, _ := a.matchBuiltinCommand("diff")
	if err = cmd.Run(&launcherSession{app: a}, ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	for !p.process.Running() && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = p.process.Call(ctx, sdk.Command{Action: "status"}); err != nil || ctx.Err() != nil {
		t.Fatal("未成功启动", err)
	}
	p.process.Close()
	if err = m.Remove(item); err != nil {
		t.Fatal(err)
	}
	delete(a.storePage.installed, item.ID)
	check(false)
}

func TestLightAndNativeStorePackages(t *testing.T) {
	if os.Getenv("TOOLBOX_STORE_LIVE") == "" {
		t.Skip("仅显式运行本机候选包验证")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, appName, "local-store")
	m := store.Manager{Dir: t.TempDir(), Local: true, Platform: storePlatform, Host: "3.0.0"}
	if err = os.Symlink(filepath.Join(source, "packages"), filepath.Join(m.Dir, "packages")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(source, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	catalog, err := store.Read(f)
	if err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.storePage = storeView{ctx: t.Context(), manager: m, catalog: catalog, installed: map[string]store.State{}}
	a.settings.HasCompletedOnboarding = true
	a.settings.LauncherVSCodeCommand = "edit"
	a.settings.LauncherWebSearchEngines = []LauncherSearchEngine{{ID: "custom", Command: "q1", URL: "https://example.org/?q=%s"}}
	for _, id := range []string{"vscode", "trae", "fork", "web-search", "ai-chat", "image-compress", "translate", "screenshot"} {
		items := catalog.Search(id, storePlatform)
		if len(items) != 1 {
			t.Fatal("找不到候选包", id)
		}
		item := items[0]
		if on := a.pluginSwitch(id); on != nil {
			*on = true
		}
		for i := 0; i < 2; i++ {
			if _, err = m.Install(t.Context(), item, store.State{}); err != nil {
				t.Fatal(id, err)
			}
			a.storePage.installed, err = m.Load()
			if err != nil {
				t.Fatal(err)
			}
			a.syncPlugins()
			if !a.pluginEnabled(id) {
				t.Fatal("未注册", id)
			}
			if id == "web-search" && (len(a.webSearchPresets()) != 3 || len(a.webSearchEngines()) != 1) {
				t.Fatal("网页预设或已有配置丢失")
			}
			if item.Type == "project" {
				src := a.projectSources()
				if len(src) != 1 || src[0].gitOnly != (id == "fork") || id == "vscode" && src[0].prefix != "edit" {
					t.Fatal(src)
				}
			}
			tt := ui.NewTester(a.view, 1080, 1200)
			tt.Frame()
			if !tt.HasText(item.Name) {
				t.Fatal("缺少卡片", id)
			}
			if err = m.Remove(item); err != nil {
				t.Fatal(err)
			}
			delete(a.storePage.installed, id)
			a.syncPlugins()
			tt.Frame()
			if tt.HasText(item.Name) || a.plugins[id] != nil || len(a.projectSources()) != 0 || len(a.webSearchEngines()) != 0 || len(a.pluginCommands) != 0 {
				t.Fatal("卸载后入口残留", id)
			}
		}
	}
}

// 线上商店与本地插件商店的列表、安装状态分离，运行时按 dev > local > store 覆盖。
func TestLocalStoreSeparation(t *testing.T) {
	enableTestDevMode(t)
	dir := t.TempDir()
	online := store.Manager{Dir: filepath.Join(dir, "store"), Platform: storePlatform, Host: "3.0.0"}
	local := store.Manager{Dir: filepath.Join(dir, "local-store"), Platform: storePlatform, Host: "3.0.0", Local: true}
	diff := sdk.Manifest{ID: "file-diff", Name: "文件对比", Keyword: "diff", APIVersion: 1}
	example := sdk.Manifest{ID: "example", Name: "插件示例", Keyword: "example", APIVersion: 1}
	onlineDiff := store.Plugin{Manifest: diff, Version: "0.1.0", Assets: map[string]store.Asset{storePlatform: {Entry: "file-diff", Size: 1}}}
	onlineExample := store.Plugin{Manifest: example, Version: "0.1.0", Assets: map[string]store.Asset{storePlatform: {Entry: "example", Size: 1}}}
	localDiff := onlineDiff
	localDiff.Version = "0.2.0"
	a := newTestApp()
	a.settings.LocalDebug = true
	a.storePage = storeView{ctx: t.Context(), manager: online, installed: map[string]store.State{}, catalog: store.Catalog{Plugins: []store.Plugin{onlineDiff, onlineExample}}}
	a.localStorePage = storeView{ctx: t.Context(), manager: local, installed: map[string]store.State{}, catalog: store.Catalog{Plugins: []store.Plugin{localDiff}}, local: true}

	if items, _ := a.storeItems(&a.storePage); len(items) != 2 {
		t.Fatal("线上商店列表混入了本地插件", len(items))
	}
	if items, _ := a.storeItems(&a.localStorePage); len(items) != 1 || items[0].ID != "file-diff" || items[0].Version != "0.2.0" {
		t.Fatal("本地商店列表不正确")
	}

	a.storePage.installed["file-diff"] = store.State{Current: onlineDiff}
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != online.Manifest(onlineDiff).Entry {
		t.Fatal("线上安装未生效")
	}
	a.localStorePage.installed["file-diff"] = store.State{Current: localDiff}
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != local.Manifest(localDiff).Entry {
		t.Fatal("本地候选未覆盖线上")
	}
	dev := localDiff.Manifest
	dev.Entry = filepath.Join(dir, "dev-plugins", "file-diff-test")
	a.devManifests = []sdk.Manifest{dev}
	a.syncPlugins()
	if p := a.plugins["file-diff"]; p.manifest.Entry != dev.Entry || !p.process.Development {
		t.Fatal("热重载未优先")
	}
	a.devManifests = nil
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != local.Manifest(localDiff).Entry {
		t.Fatal("退出热重载后未回到本地候选")
	}
	delete(a.localStorePage.installed, "file-diff")
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != online.Manifest(onlineDiff).Entry {
		t.Fatal("卸载本地后未回落线上安装")
	}

	// 本地页只读展示热重载区块，线上商店不显示。
	a.devManifests = []sdk.Manifest{dev}
	a.section = "local-store"
	tt := ui.NewTester(a.view, 1080, 900)
	tt.Frame()
	if !tt.HasText("热重载中") || tt.HasText("插件示例") {
		t.Fatal("本地插件页内容错误", tt.Texts())
	}
	a.settings.LocalDebug = false
	a.section = "store"
	tt.Frame()
	if tt.HasText("热重载中") || !tt.HasText("插件示例") {
		t.Fatal("线上商店混入了热重载内容", tt.Texts())
	}

	// 本地调试关闭后侧栏只显示插件商店，本地安装和热重载插件都不再参与运行时合并。
	a.storePage.installed["file-diff"] = store.State{Current: onlineDiff}
	a.localStorePage.installed["file-diff"] = store.State{Current: localDiff}
	a.settings.LocalDebug = false
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != online.Manifest(onlineDiff).Entry {
		t.Fatal("关闭本地调试后仍受本地安装影响")
	}
	a.devManifests = []sdk.Manifest{dev}
	a.syncPlugins()
	if a.plugins["file-diff"].manifest.Entry != online.Manifest(onlineDiff).Entry {
		t.Fatal("关闭本地调试后仍加载了热重载插件")
	}
	if a.sectionVisible("local-store") || !a.sectionVisible("store") {
		t.Fatal("关闭本地调试后侧栏应只显示插件商店")
	}
	a.settings.LocalDebug = true
	if !a.sectionVisible("local-store") || a.sectionVisible("store") {
		t.Fatal("开启本地调试后侧栏应只显示本地插件")
	}
}

// 本地调试开关切换侧栏入口：开启只显示本地插件，关闭只显示插件商店。
func TestLocalDebugToggle(t *testing.T) {
	enableTestDevMode(t)
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.section = "store"
	a.localStorePage.installed = map[string]store.State{"file-diff": {Current: store.Plugin{Manifest: sdk.Manifest{ID: "file-diff"}}}}
	a.setLocalDebug(true)
	if a.section != "local-store" || !a.settings.LocalDebug || !a.sectionVisible("local-store") || a.sectionVisible("store") {
		t.Fatal("开启本地调试后入口状态错误", a.section)
	}
	a.setLocalDebug(false)
	if a.section != "store" || a.settings.LocalDebug || a.sectionVisible("local-store") || !a.sectionVisible("store") {
		t.Fatal("关闭本地调试后入口状态错误", a.section)
	}
	if len(a.localStorePage.installed) != 0 {
		t.Fatal("关闭本地调试后应卸下本地安装")
	}
	cfg, err := loadConfig(a.configPath)
	if err != nil || cfg.Settings.LocalDebug {
		t.Fatal("本地调试状态保存错误", err)
	}
}

func TestStoreIgnoresInactiveDevManifests(t *testing.T) {
	a := newTestApp()
	a.storePage.ctx = t.Context()
	a.settings.LocalDebug = false
	a.devManifests = []sdk.Manifest{{ID: "example"}}
	a.syncPlugins()
	if len(a.plugins) != 0 {
		t.Fatal("关闭本地调试后不应加载残留开发清单")
	}
}

func enableTestDevMode(t *testing.T) {
	old := devMode
	t.Cleanup(func() { devMode = old })
	devMode = true
}

// 本地调试开关位于设置页的应用行为卡片中。
func TestLocalDebugSwitchInSettings(t *testing.T) {
	enableTestDevMode(t)
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.section = "settings"
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if !tt.HasText("本地调试") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("本地调试开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.LocalDebug || a.sectionVisible("store") || !a.sectionVisible("local-store") {
		t.Fatal("设置页开关未生效")
	}
	if err := tt.Click("本地调试开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.LocalDebug || !a.sectionVisible("store") || a.sectionVisible("local-store") {
		t.Fatal("设置页开关关闭未生效")
	}
}
