package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"toolbox/internal/store"
)

func legacyFixture(t *testing.T, path string) Config {
	t.Helper()
	cfg := defaultConfig()
	cfg.SchemaVersion = 17
	s := &cfg.Settings
	s.SchemaVersion = 17
	s.Hotkeys = HotkeySettings{Launcher: "Alt+J", Translate: "Ctrl+Alt+T", Screenshot: "F6"}
	s.TranslationEnabled = false
	s.ScreenshotEnabled = false
	s.ImageCompress.Enabled = false
	s.ImageCompress.Command = "zipimg"
	s.ImageCompress.QuotaRefreshHours = 0
	s.ImageCompress.TinyPNGKeys = []TinyPNGKey{{Key: "fixture", Usage: 9}}
	s.LauncherSearchApps = false
	s.LauncherVSCodeEnabled = true
	s.LauncherVSCodeFolders = []string{"项目"}
	s.LauncherVSCodeCommand = "edit"
	s.LauncherWebSearchEnabled = true
	s.LauncherWebSearchEngines = []LauncherSearchEngine{{ID: "custom", Command: "lookup", URL: "https://example.org/?q=%s"}}
	s.LegacyAISuppliers = json.RawMessage(`[{"id":"test"}]`)
	s.LightTheme = true
	s.HasCompletedOnboarding = true
	if err := saveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestUpgradeConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := loadVersionedConfig(path, true)
	if err != nil || len(cfg.Settings.PendingPlugins) != 0 {
		t.Fatal("全新安装不应恢复旧工具", err)
	}
	old := legacyFixture(t, path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := loadVersionedConfig(path, false)
	if err != nil || len(dev.Settings.PendingPlugins) > 0 {
		t.Fatal("开发版不应自动恢复", err)
	}
	got, err := loadVersionedConfig(path, true)
	if err != nil {
		t.Fatal(err)
	}
	// RawMessage 保留落盘时的缩进，按原始文件比较旧供应商数据。
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	old.SchemaVersion = configSchemaVersion
	old.Settings.SchemaVersion = configSchemaVersion
	old.Settings.PendingPlugins = legacyTools()
	if !reflect.DeepEqual(old.Settings, got.Settings) || len(got.Providers) != len(old.Providers) {
		t.Fatal("迁移改变了旧配置")
	}
	if _, err = loadVersionedConfig(path, true); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "config.v2-*.bak"))
	if err != nil || len(files) != 1 {
		t.Fatal("重复启动应只生成一次备份", err)
	}
	backup, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(raw, backup) {
		t.Fatal("备份内容与原件不一致")
	}
	if info, e := os.Stat(files[0]); e != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("配置备份权限不正确")
	}
}

func TestUpgradeFailure(t *testing.T) {
	for _, data := range []string{"null", "{", "{}", `{"schemaVersion":99,"settings":{}}`, `{"settings":{"schemaVersion":99}}`} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := loadVersionedConfig(path, true)
		if err == nil {
			t.Fatal("无效配置未拦截")
		}
		a := newTestApp()
		a.configPath = path
		a.loadErr = err.Error()
		if a.persist() == nil {
			t.Fatal("读取失败不允许写入")
		}
		if got, e := os.ReadFile(path); e != nil || string(got) != data {
			t.Fatal("原件被修改")
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	legacyFixture(t, path)
	raw, _ := os.ReadFile(path)
	if err := os.Mkdir(path+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := loadVersionedConfig(path, true); err == nil {
		t.Fatal("写入失败应中止迁移")
	}
	if got, e := os.ReadFile(path); e != nil || !bytes.Equal(got, raw) {
		t.Fatal("失败后原配置丢失")
	}
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if _, err := loadVersionedConfig(path, true); err != nil {
		t.Fatal(err)
	}
}

type offlineUpgrade struct{}

func (offlineUpgrade) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("离线演练")
}

func TestUpgradeOffline(t *testing.T) {
	m := store.Manager{Dir: t.TempDir(), Platform: storePlatform, Host: "3.0.0", Client: &http.Client{Transport: offlineUpgrade{}}}
	if states, err := restoreLegacyTools(t.Context(), m, legacyTools(), false); err == nil || len(states) != 0 {
		t.Fatal("离线缺包不能误报成功")
	}
	a := newTestApp()
	a.section = "store"
	a.settings.PendingPlugins = legacyTools()
	a.storePage.ready = true
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if !tt.HasText("重试恢复") {
		t.Fatal("离线恢复缺少重试入口")
	}
	a.settings.PendingPlugins = nil
	tt.Frame()
	if tt.HasText("重试恢复") {
		t.Fatal("恢复完成仍显示重试")
	}
}

// 仅使用本机候选索引，安装和迁移操作全部发生在临时目录。
func TestUpgradePreview(t *testing.T) {
	if os.Getenv("TOOLBOX_STORE_LIVE") == "" {
		t.Skip("需要本地候选包")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacyFixture(t, path)
	cfg, err := loadVersionedConfig(path, true)
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, appName, "local-store")
	m := store.Manager{Dir: filepath.Join(dir, "store"), Platform: storePlatform, Host: "3.0.0", Local: true, Client: &http.Client{Transport: offlineUpgrade{}}}
	if err = os.Mkdir(m.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(source, "packages"), filepath.Join(m.Dir, "packages")); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(source, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var catalog store.Catalog
	if err = json.Unmarshal(index, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Plugins = slices.DeleteFunc(catalog.Plugins, func(p store.Plugin) bool { return p.ID == "file-diff" })
	partial, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(m.Dir, "index.json")
	if err = os.WriteFile(dest, partial, 0600); err != nil {
		t.Fatal(err)
	}
	states, err := restoreLegacyTools(t.Context(), m, cfg.Settings.PendingPlugins, false)
	if err == nil || len(states) != 8 {
		t.Fatal("应成功恢复八项并保留一个失败项", len(states), err)
	}
	// 模拟安装后进程中断，重启根据已签名的安装记录去重。
	a := newTestApp()
	a.configPath = path
	a.settings = cfg.Settings
	a.providers = cfg.Providers
	a.storePage = storeView{manager: m, ctx: t.Context()}
	a.storePage.installed, err = m.Load()
	if err != nil {
		t.Fatal(err)
	}
	a.recordRestored()
	again, err := loadVersionedConfig(path, true)
	if err != nil || !slices.Equal(again.Settings.PendingPlugins, []string{"file-diff"}) {
		t.Fatal("未保存剩余进度", err)
	}
	if err = os.WriteFile(dest, index, 0600); err != nil {
		t.Fatal(err)
	}
	rest, err := restoreLegacyTools(t.Context(), m, again.Settings.PendingPlugins, true)
	if err != nil || len(rest) != 1 {
		t.Fatal("恢复重试失败", err)
	}
	a.storePage.installed, err = m.Load()
	if err != nil {
		t.Fatal(err)
	}
	a.recordRestored()
	a.syncPlugins()
	if len(a.plugins) != 9 || !a.pluginEnabled("vscode") || !a.pluginEnabled("web-search") || a.pluginEnabled("translate") || a.pluginEnabled("screenshot") || a.pluginEnabled("image-compress") {
		t.Fatal("开关或插件注册不正确")
	}
	if err = m.Remove(rest["file-diff"].Current); err != nil {
		t.Fatal(err)
	}
	final, err := loadVersionedConfig(path, true)
	if err != nil || len(final.Settings.PendingPlugins) != 0 || final.Settings.Hotkeys != cfg.Settings.Hotkeys {
		t.Fatal("用户卸载后不应重装或重置快捷键", err)
	}
}
