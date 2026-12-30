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
		{"commands_1080", "overview", 1080, 760, false},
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
		if s.name == "commands_1080" {
			a.configModal = "commands"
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
	launcher, _ := newTestLauncherSession()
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
	fork, _ := newTestLauncherSession()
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
