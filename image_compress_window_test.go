package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

// tiny 不再是内置命令：触发词由 ImageCompressSettings.Command 配置，
// 匹配走 launcherActions 的图片压缩触发行，冲突校验不再把它算进内置命令。
func TestTinyTriggerWordMatching(t *testing.T) {
	a := newTestApp()
	a.settings.ImageCompress = defaultImageCompressSettings()
	if got := a.imageCompressCommand(); got != "tiny" {
		t.Errorf("默认触发词应为 tiny，实际 %q", got)
	}
	if newApp().isBuiltinCommand("tiny") {
		t.Error("tiny 已移出内置命令表，不应再被 isBuiltinCommand 命中")
	}
	s := &launcherSession{app: a, query: "ti"}
	actions := s.launcherActions()
	found := false
	for _, it := range actions {
		if it.action == launcherActionImageCompress && it.path == "launcher-action-image-compress" {
			found = true
		}
	}
	if !found {
		t.Errorf("输入 ti 应出现图片压缩触发行，实际 %+v", actions)
	}
}

func TestConfigMigrationAddsImageCompressDefaults(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 10
	cfg.Settings.SchemaVersion = 10
	cfg.Settings.ImageCompress = ImageCompressSettings{}
	migrateConfig(&cfg)
	got := cfg.Settings.ImageCompress
	if got.Engine != "local" || !got.Enabled || got.JPEGQuality != 80 || got.WebPQuality != 80 || got.PNGLevel != 3 || got.MaxEdge != 0 {
		t.Fatalf("v10→v13 默认值不正确：%+v", got)
	}
	if !got.PNGLossy {
		t.Fatal("新配置应默认开启 PNG 有损量化")
	}
	if got.CloudConcurrency != defaultCloudConcurrency {
		t.Fatalf("云端并发张数应默认 %d，实际 %d", defaultCloudConcurrency, got.CloudConcurrency)
	}
	if got.QuotaRefreshHours != defaultQuotaRefreshHours {
		t.Fatalf("额度刷新间隔应默认 %d 小时，实际 %d", defaultQuotaRefreshHours, got.QuotaRefreshHours)
	}
	if cfg.SchemaVersion != configSchemaVersion {
		t.Fatalf("版本应升到 %d，实际 %d", configSchemaVersion, cfg.SchemaVersion)
	}
}

// v17 给云端额度加自动刷新间隔，老配置的零值补成默认 6 小时。
func TestConfigMigrationAddsQuotaRefreshHours(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 16
	cfg.Settings.SchemaVersion = 16
	cfg.Settings.ImageCompress.QuotaRefreshHours = 0
	migrateConfig(&cfg)
	if got := cfg.Settings.ImageCompress.QuotaRefreshHours; got != defaultQuotaRefreshHours {
		t.Fatalf("v16→v17 应补成 %d 小时，实际 %d", defaultQuotaRefreshHours, got)
	}
}

// v17 之后 0 是用户主动关闭自动刷新，迁移不能再把它补回默认值。
func TestConfigMigrationKeepsQuotaRefreshOff(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 17
	cfg.Settings.SchemaVersion = 17
	cfg.Settings.ImageCompress.QuotaRefreshHours = 0
	migrateConfig(&cfg)
	if got := cfg.Settings.ImageCompress.QuotaRefreshHours; got != 0 {
		t.Fatalf("用户关闭后不应被迁移改回默认值，实际 %d", got)
	}
}

// v15 给 PNGLossy 补默认值：老配置只做过无损压缩，切图基本压不动，需要补成开启。
func TestConfigMigrationEnablesPNGLossy(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 14
	cfg.Settings.SchemaVersion = 14
	cfg.Settings.ImageCompress.PNGLossy = false
	migrateConfig(&cfg)
	if !cfg.Settings.ImageCompress.PNGLossy {
		t.Fatal("v14→v15 应默认开启 PNG 有损量化")
	}
}

// v16 给云端批量加并发张数，老配置的零值补成默认的 3 张。
func TestConfigMigrationAddsCloudConcurrency(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 15
	cfg.Settings.SchemaVersion = 15
	cfg.Settings.ImageCompress.CloudConcurrency = 0
	migrateConfig(&cfg)
	if got := cfg.Settings.ImageCompress.CloudConcurrency; got != defaultCloudConcurrency {
		t.Fatalf("v15→v16 应补成 %d 张，实际 %d", defaultCloudConcurrency, got)
	}
}

// v14 起图片压缩的触发词从内置命令变成用户配置，老配置补默认值 tiny。
func TestConfigMigrationAddsImageCompressCommand(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 13
	cfg.Settings.SchemaVersion = 13
	cfg.Settings.ImageCompress.Command = ""
	migrateConfig(&cfg)
	if cfg.Settings.ImageCompress.Command != "tiny" {
		t.Fatalf("v13→v14 应补默认触发词 tiny，实际 %q", cfg.Settings.ImageCompress.Command)
	}

	// v13 起版本统一升到当前值，但用户已改过的触发词不能被覆盖。
	cfg = defaultConfig()
	cfg.SchemaVersion = 14
	cfg.Settings.SchemaVersion = 14
	cfg.Settings.ImageCompress.Command = "img"
	migrateConfig(&cfg)
	if cfg.Settings.ImageCompress.Command != "img" {
		t.Fatalf("v14 用户自定义触发词不应被覆盖：%q", cfg.Settings.ImageCompress.Command)
	}
}

func TestConfigMigrationEnablesExistingImageCompressor(t *testing.T) {
	cfg := defaultConfig()
	cfg.SchemaVersion = 11
	cfg.Settings.SchemaVersion = 11
	cfg.Settings.ImageCompress.Enabled = false
	cfg.Settings.ImageCompress.Engine = "tinypng"
	migrateConfig(&cfg)
	if !cfg.Settings.ImageCompress.Enabled || cfg.Settings.ImageCompress.Engine != "tinypng" {
		t.Fatalf("v11→v12 应只补开关并保留已有参数：%+v", cfg.Settings.ImageCompress)
	}
}

func TestConfigMigrationMapsPNGOptimizeToLevel(t *testing.T) {
	for _, tc := range []struct {
		name    string
		legacy  bool
		wantLvl int
	}{
		{"勾选过最佳无损压缩", true, 6},
		{"没勾选", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultConfig()
			cfg.SchemaVersion = 12
			cfg.Settings.SchemaVersion = 12
			legacy := tc.legacy
			cfg.Settings.ImageCompress.LegacyPNGOptimize = &legacy
			migrateConfig(&cfg)
			if cfg.Settings.ImageCompress.PNGLevel != tc.wantLvl {
				t.Fatalf("v12→v13 应映射成 %d，实际 %d", tc.wantLvl, cfg.Settings.ImageCompress.PNGLevel)
			}
			if cfg.Settings.ImageCompress.LegacyPNGOptimize != nil {
				t.Fatal("迁移后不应再保留旧勾选框字段")
			}
		})
	}
}

func TestImageCompressFeatureCardAndCommandSwitch(t *testing.T) {
	a := newTestApp()
	a.settings.HasCompletedOnboarding = true
	tt := ui.NewTester(a.view, 1100, 1200)
	tt.Frame()
	for _, text := range []string{"图片压缩", "图片压缩开关", "图片压缩设置"} {
		if !tt.HasText(text) {
			t.Errorf("功能中心缺少 %q：%q", text, tt.Texts())
		}
	}

	s := &launcherSession{app: a, query: "tiny"}
	got := s.launcherActions()
	hasTiny := len(got) == 1 && got[0].action == launcherActionImageCompress
	if !hasTiny {
		t.Fatalf("开启时应显示 tiny 触发行：%+v", got)
	}
	a.settings.ImageCompress.Enabled = false
	if got := s.launcherActions(); len(got) != 0 {
		t.Fatalf("关闭后应隐藏 tiny 触发行：%+v", got)
	}
}

// 功能卡片标题旁应外显唤起方式：快捷键 pill、触发词 pill；网页搜索
// 多引擎无单一触发词，不外显。快捷键文案按平台格式化后比较，
// 测试在 windows-latest 上也要过（非 macOS 不做符号替换）。
func TestHomeFeatureTriggerPills(t *testing.T) {
	a := newSourceTestApp()
	a.settings.HasCompletedOnboarding = true
	a.settings.Hotkeys = defaultHotkeys()
	a.settings.LauncherVSCodeCommand = "code"
	a.settings.LauncherTraeCommand = "trae"
	a.settings.LauncherForkCommand = "fork"
	tt := ui.NewTester(a.view, 1100, 1500)
	tt.Frame()
	want := []string{
		"快捷键 " + formatHotkey(a.settings.Hotkeys.Translate),
		"快捷键 " + formatHotkey(a.settings.Hotkeys.Screenshot),
		"触发词 code", "触发词 trae", "触发词 fork",
	}
	for _, text := range want {
		if !tt.HasText(text) {
			t.Errorf("功能中心缺少外显 %q", text)
		}
	}
	// 图片压缩的触发词 pill 与其他功能同一形态（只读），编辑入口在设置弹框。
	if !tt.HasText("触发词 tiny") {
		t.Error("图片压缩卡片应有触发词 pill")
	}
}

// 改图片压缩触发词：正常保存生效；与内置命令/快速打开触发词冲突时
// 回退默认 tiny 并给出原因。
func TestImageCompressCommandConflict(t *testing.T) {
	a := newTestApp()
	a.settings.LauncherWebSearchEngines = []LauncherSearchEngine{{Name: "百度", Command: "bd", URL: "https://www.baidu.com/s?wd=%s"}}
	if reason := a.imageCompressCommandConflict("settings"); reason == "" {
		t.Error("与内置命令重名应返回冲突原因")
	}
	if reason := a.imageCompressCommandConflict("code"); reason == "" {
		t.Error("与 VS Code 触发词重名应返回冲突原因")
	}
	if reason := a.imageCompressCommandConflict("bd"); reason == "" {
		t.Error("与网页搜索触发词重名应返回冲突原因")
	}
	if reason := a.imageCompressCommandConflict("img"); reason != "" {
		t.Errorf("未冲突的触发词不应报错：%q", reason)
	}
}
