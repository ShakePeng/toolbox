package main

import (
	"context"
	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"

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
		if err := tt.Click("详情Fork 快速打开"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("触发词：fork") || !tt.HasText("快捷键："+formatHotkey(fork.Hotkey)) {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("版本记录"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("最新") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("关闭详情"); err != nil {
			t.Fatal(err)
		}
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
		if err := tt.Click("详情插件示例"); err != nil {
			t.Fatal(err)
		}
		a.details.data = store.Details{ID: "example", Description: "对比两份文件或两段文字。", Features: []string{"并排查看内容", "直接粘贴文本"}, Usage: "通过启动器打开插件。", Versions: []store.VersionNote{{Version: "0.1.0", Date: "2026-12-29", ReleaseNotes: "### 新增\n- 对比两份文件"}, {Version: "0.0.1", Date: "2026-12-28", ReleaseNotes: "- 首次发布"}}}
		tt.Frame()
		snapshot("detail")
		if !tt.HasText("主要功能") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("版本记录"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		snapshot("history")
		if !tt.HasText("当前安装") || !tt.HasText("• 首次发布") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("关闭详情"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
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
		if err := tt.Click("卸载插件示例"); err != nil {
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
	a.devManifests = []sdk.Manifest{dev}
	check(true)
	if !a.plugins[item.ID].process.Development || len(a.pluginCommands) != 1 {
		t.Fatal("开发版接管失败")
	}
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

func TestBatchUpdate(t *testing.T) {
	a := newTestApp()
	a.section = "store"
	v := &a.storePage
	v.ready = true
	v.manager = store.Manager{Platform: storePlatform, Host: "3.2.0"}
	v.installed = map[string]store.State{}
	v.query = "无匹配项"
	v.filter = "image"
	a.projects = map[string]*debugProject{"debug": {cancel: func() {}}}
	for _, id := range []string{"demo", aiSupplierID, "debug", "new", "incompatible"} {
		item := store.Plugin{Manifest: sdk.Manifest{ID: id, Name: id, APIVersion: sdk.APIVersion}, Version: "1.0.0", Assets: map[string]store.Asset{storePlatform: {Entry: "demo", Size: 100}}}
		if id != "new" {
			v.installed[id] = store.State{Current: item}
		}
		if id == "incompatible" {
			item.MinHost = "9.0.0"
		}
		item.Version = "1.1.0"
		item.Permissions = []string{"ai"}
		v.catalog.Plugins = append(v.catalog.Plugins, item)
	}
	tt := ui.NewTester(a.view, 900, 640)
	tt.Frame()
	if err := tt.Click("一键更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("更新 2 个插件？") || !tt.HasText("v1.0.0 → v1.1.0") || !tt.HasText("新增权限：AI供应商 · 调用宿主配置的AI供应商") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.batch != nil || a.storeBusy != "" {
		t.Fatal("取消后不应开始更新")
	}
	if err := tt.Click("一键更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.projects["demo"] = &debugProject{cancel: func() {}}
	a.plugins[aiSupplierID] = &devPlugin{pending: 1}
	if err := tt.Click("确认更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.batch != nil || a.storeBusy != "" || a.toastMsg != "已更新 0 个插件，未更新：demo、ai-supplier" {
		t.Fatal("应跳过占用项并汇总结果", a.toastMsg)
	}
}
