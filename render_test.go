package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRenderSnapshots 是开发用辅助：把各页面在不同窗口宽度下渲染成 PNG，方便核对响应式。
// 仅在设置 RENDER=1 时运行：
//
//	RENDER=1 go test -run TestRenderSnapshots -v
func TestRenderSnapshots(t *testing.T) {
	if os.Getenv("RENDER") == "" {
		t.Skip("set RENDER=1 to render snapshots")
	}
	outDir := filepath.Join(os.TempDir(), "toolbox_render")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	type snapshot struct {
		name string
		sec  string
		w, h int
		open bool
	}
	snaps := []snapshot{
		{"overview_light_1080", "overview", 1080, 760, false},
		{"overview_1080", "overview", 1080, 760, false},
		// 用高窗口检查全部功能行。
		{"overview_full_1080", "overview", 1080, 1500, false},
		{"overview_vscode_modal_1080", "overview", 1080, 900, false},
		{"overview_websearch_modal_1080", "overview", 1080, 900, false},
		{"overview_fork_modal_1080", "overview", 1080, 900, false},
		{"commands_1080", "commands", 1080, 760, false},
		{"ai_1080", "ai", 1080, 760, false},
		{"settings_1080", "settings", 1080, 760, false},
		{"translate_light", "overview", 900, 640, false},
		{"overview_translate_modal_1080", "overview", 1080, 900, false},
		{"overview_screenshot_modal_1080", "overview", 1080, 900, false},
		{"overview_image_compress_modal_1080", "overview", 1080, 900, false},
		{"modal_launcher_hotkey_1080", "overview", 1080, 760, false},
		{"modal_provider_1080", "overview", 1080, 760, true},
		// 从功能设置弹框里打开的供应商编辑，跟随主窗口主题。
		{"modal_provider_from_feature_1080", "overview", 1080, 900, true},
		// 收窄到最小窗口，验证堆叠/降列
		{"overview_900", "overview", 900, 640, false},
		{"overview_full_900", "overview", 900, 1500, false},
	}

	for _, s := range snaps {
		a := newTestApp()
		a.section = s.sec
		var err error
		a.icon, err = ui.DecodeBitmap(iconPNG)
		if err != nil {
			t.Fatal(err)
		}
		a.settings.HasCompletedOnboarding = true
		a.settings.LightTheme = s.name == "overview_light_1080" || s.name == "translate_light"
		if s.name == "overview_vscode_modal_1080" {
			a.settings.LauncherVSCodeEnabled = true
			a.settings.LauncherVSCodeCommand = "code"
			a.settings.LauncherVSCodeFolders = []string{"~/projects", "~/work"}
			a.featureModal = "vscode"
		}
		// 弹框快照：验证各功能设置弹框的排版。
		if s.name == "overview_websearch_modal_1080" {
			a.settings.LauncherWebSearchEnabled = true
			a.featureModal = "websearch"
		}
		if s.name == "overview_fork_modal_1080" {
			a.settings.LauncherForkEnabled = true
			a.settings.LauncherForkCommand = "fork"
			a.settings.LauncherForkFolders = []string{"~/workSpace", "~/studySpace"}
			a.featureModal = "fork"
		}
		if s.name == "overview_translate_modal_1080" || s.name == "translate_light" {
			a.featureModal = "translate"
		}
		if s.name == "overview_screenshot_modal_1080" {
			a.featureModal = "screenshot"
		}
		if s.name == "overview_image_compress_modal_1080" {
			a.featureModal = "image-compress"
		}
		if s.name == "modal_provider_from_feature_1080" {
			a.featureModal = "translate"
		}
		if s.name == "modal_launcher_hotkey_1080" {
			a.configModal = "launcher-hotkey"
		}
		if s.open {
			a.draft = newDraft(2, a.providers[2]) // openai
		}
		tt := ui.NewTester(a.view, s.w, s.h)
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatalf("%s: empty image", s.name)
		}
		f, err := os.Create(filepath.Join(outDir, s.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		t.Logf("wrote %s.png", s.name)
	}

	// 启动器浮窗使用独立会话，和主窗口分开渲染：空查询展示触发词与快捷键，
	// 有查询时按结果数量自适应高度。
	launcher, _, _ := newTestLauncherSession()
	renderLauncher := func(name string, query string) {
		launcher.query = query
		launcher.rebuildResults()
		lt := ui.NewTester(launcher.view, launcherWidth, launcher.desiredHeight())
		lt.Frame()
		img := lt.Image()
		if img == nil {
			t.Fatalf("%s: empty image", name)
		}
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		t.Logf("wrote %s.png", name)
	}
	launcher.app.settings.LauncherVSCodeEnabled = true
	launcher.app.settings.LauncherForkEnabled = true
	launcher.app.settings.Hotkeys = defaultHotkeys()
	renderLauncher("launcher_window_empty", "")
	launcher.app.settings.LauncherVSCodeEnabled = false
	launcher.app.settings.LauncherForkEnabled = false
	renderLauncher("launcher_window", "code")
	launcher.app.settings.LightTheme = true
	renderLauncher("launcher_light", "code")

	// VSCode 项目模式：输入 code + 空格后列出配置目录的下一级项目。
	project, _ := newTestProjectLauncher()
	project.query = "code "
	project.rebuildResults()
	renderSession("launcher_projects.png", project)

	// Fork 项目模式：只列 Git 仓库，结果图标用 Fork 应用图标。
	fork, _, _ := newTestLauncherSession()
	fork.app.settings.LauncherVSCodeEnabled = false
	fork.app.settings.LauncherForkEnabled = true
	fork.app.settings.LauncherForkCommand = "fork"
	fork.app.settings.LauncherForkFolders = []string{"/repos"}
	fork.projects = []launcherProjectEntry{
		{path: "/repos/alpha", name: "Alpha", root: "/repos", nameLower: "alpha", pathLower: "/repos/alpha"},
		{path: "/repos/beta", name: "Beta", root: "/repos", nameLower: "beta", pathLower: "/repos/beta"},
	}
	fork.projectsLoaded = true
	fork.projectRootsSig = "fork\x00/repos"
	fork.query = "fork "
	fork.rebuildResults()
	renderSession("launcher_fork_projects.png", fork)

	// 图片压缩是独立窗口，分别检查空态、混合队列和设置页。
	compressor := &imageCompressSession{app: newTestApp()}
	compressor.syncSettingDrafts()
	renderImageCompress("image_compress_empty.png", compressor)
	compressor.items = []*imageCompressItem{
		{ID: 1, SourcePath: "/tmp/example.png", Format: imageFormatPNG, OriginalSize: 240000, Data: make([]byte, 120000), Status: tinyDone, Selected: true},
		{ID: 2, SourcePath: "/tmp/photo.jpg", Format: imageFormatJPEG, OriginalSize: 180000, Status: tinyProcessing},
		{ID: 3, SourcePath: "/tmp/broken.webp", Format: imageFormatWebP, OriginalSize: 9000, Status: tinyError, Err: "读取图片失败"},
	}
	compressor.nextID = 3
	// 切到云端并配一把 Key，让标题栏的剩余额度也进快照。
	compressor.app.settings.ImageCompress.Engine = "tinypng"
	compressor.app.settings.ImageCompress.TinyPNGKeys = []TinyPNGKey{{Key: "0123456789abcdef0123456789abcdef", Usage: 42}}
	renderImageCompress("image_compress_items.png", compressor)
	settings := &imageCompressSession{app: newTestApp(), settingsOpen: true}
	settings.syncSettingDrafts()
	renderImageCompress("image_compress_settings.png", settings)
	cloud := &imageCompressSession{app: newTestApp(), settingsOpen: true}
	cloud.app.settings.ImageCompress.Engine = "tinypng"
	cloud.app.settings.ImageCompress.TinyPNGKeys = []TinyPNGKey{{Key: "0123456789abcdef0123456789abcdef", Usage: 42}}
	cloud.syncSettingDrafts()
	renderImageCompress("image_compress_settings_cloud.png", cloud)

	// 划词翻译浮窗（极简聚焦布局）：深色、浅色、编辑态、加载/报错混排。
	renderTranslation := func(name string, s *translationSession) {
		tt := ui.NewTester(s.view, translationWidth, s.estimatedHeight())
		tt.Frame()
		img := tt.Image()
		if img == nil {
			panic("空快照：" + name)
		}
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			panic(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			panic(err)
		}
		t.Logf("wrote %s (%dx%d)", name, translationWidth, s.estimatedHeight())
	}
	transResults := []translationResult{
		{ProviderID: "ai", Name: "AI 翻译", Kind: "openai-compatible", Model: "gpt-4o-mini", Text: "当外部依赖出现故障时，优雅降级能够让界面保持可用状态。", Detected: "en", Cached: true},
		{ProviderID: "google", Name: "Google 翻译", Kind: "google", Text: "当外部依赖项发生故障时，优雅降级可确保用户界面保持可用。", Detected: "en", ElapsedMS: 215},
		{ProviderID: "baidu", Name: "百度翻译", Kind: "baidu", Text: "当外部依赖失败时，优雅降级可以使界面保持可用。", Detected: "en", ElapsedMS: 168},
	}
	transDark := &translationSession{
		app:     newTestApp(),
		source:  "Graceful degradation keeps the UI usable when an external dependency fails.",
		pref:    "auto",
		target:  "zh-CN",
		results: transResults,
	}
	renderTranslation("translation_dark.png", transDark)

	transLightApp := newTestApp()
	transLightApp.settings.LightTheme = true
	transLight := &translationSession{
		app:     transLightApp,
		source:  "Graceful degradation keeps the UI usable when an external dependency fails.",
		pref:    "auto",
		target:  "zh-CN",
		results: transResults,
	}
	renderTranslation("translation_light.png", transLight)

	transEdit := &translationSession{
		app:        newTestApp(),
		source:     "Hold Shift while dragging to snap along the axis.",
		sourceEdit: "Hold Shift while dragging to snap along the axis.",
		editing:    true,
		pref:       "auto",
		target:     "zh-CN",
		results: []translationResult{
			{ProviderID: "ai", Name: "AI 翻译", Kind: "openai-compatible", Model: "gpt-4o-mini", Text: "拖动时按住 Shift 键，可沿坐标轴自动对齐吸附。", Detected: "en", ElapsedMS: 480},
		},
	}
	renderTranslation("translation_edit.png", transEdit)

	transMixed := &translationSession{
		app:    newTestApp(),
		source: "Zero-allocation parsing reduces GC pressure on hot paths.",
		pref:   "auto",
		target: "zh-CN",
		results: []translationResult{
			{ProviderID: "ai", Name: "AI 翻译", Kind: "openai-compatible", Model: "gpt-4o-mini", Text: "零分配解析可以有效降低热路径上的垃圾回收……", Detected: "en", Loading: true},
			{ProviderID: "google", Name: "Google 翻译", Kind: "google", Err: "请求超时（15s），请检查代理或网络设置"},
			{ProviderID: "baidu", Name: "百度翻译", Kind: "baidu", Text: "零分配解析降低了热路径上的 GC 压力。", Detected: "en", ElapsedMS: 154},
		},
	}
	renderTranslation("translation_mixed.png", transMixed)
}

func renderImageCompress(name string, s *imageCompressSession) {
	tt := ui.NewTester(s.view, 1000, 760)
	tt.Frame()
	img := tt.Image()
	if img == nil {
		panic("空快照：" + name)
	}
	f, err := os.Create(filepath.Join(os.TempDir(), "toolbox_render", name))
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

// renderSession 把一个启动器会话渲染成 PNG 快照。
func renderSession(name string, s *launcherSession) {
	tt := ui.NewTester(s.view, launcherWidth, s.desiredHeight())
	tt.Frame()
	img := tt.Image()
	if img == nil {
		panic("空快照：" + name)
	}
	f, err := os.Create(filepath.Join(os.TempDir(), "toolbox_render", name))
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}
