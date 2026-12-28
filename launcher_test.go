package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newTestLauncherSession() (*launcherSession, *string, *string) {
	a := newSourceTestApp()
	a.settings.LauncherSearchApps = true
	a.settings.LauncherSearchFiles = true

	launched := ""
	opened := ""
	s := &launcherSession{
		app:        a,
		appsLoaded: true,
		apps: []launcherAppEntry{
			{app: mygo.InstalledApp{Name: "Visual Studio Code", Path: "/Applications/Visual Studio Code.app"},
				nameLower: "visual studio code", pathLower: "/applications/visual studio code.app", altLower: "visual studio code"},
			{app: mygo.InstalledApp{Name: "Code Runner", Path: "/Applications/Code Runner.app"},
				nameLower: "code runner", pathLower: "/applications/code runner.app", altLower: "code runner"},
		},
		files: &launcherFileIndex{
			built: true,
			entries: []launcherFileEntry{
				{path: "/Users/me/Documents/report.pdf", name: "report.pdf", dir: "/Users/me/Documents",
					nameLower: "report.pdf", pathLower: "/users/me/documents/report.pdf", depth: 1, rank: 2},
			},
		},
		icons: make(map[string]*launcherIcon),
		launchApp: func(app mygo.InstalledApp) error {
			launched = app.Name
			return nil
		},
		openPath: func(path string) error {
			opened = path
			return nil
		},
	}
	s.rebuildResults()
	return s, &launched, &opened
}

func TestLauncherViewRender(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	s.query = "code"
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)

	if !tt.HasText("Visual Studio Code") || !tt.HasText("Code Runner") {
		t.Fatalf("浮窗应显示应用结果，实际文本：%q", tt.Texts())
	}
	if !tt.HasText("↑") || !tt.HasText("↓") || !tt.HasText("↵") || !tt.HasText("打开") || !tt.HasText("Esc") || !tt.HasText("关闭") {
		t.Errorf("底部应显示键盘提示，实际文本：%q", tt.Texts())
	}
}

// 内置命令不能同时用作项目触发词，否则「命令 + 空格」会被内置命令截走。
func TestBuiltinCommandConflict(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want bool
	}{
		{"reindex", true},
		{"REINDEX", true},
		{" 重建索引 ", true},
		{"reindex2", false},
		{"重建索引列表", false},
		{"", false},
	} {
		if got := newApp().isBuiltinCommand(tc.cmd); got != tc.want {
			t.Errorf("isBuiltinCommand(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}

	// 配置被手工改成内置命令时，触发词退回默认值。
	a := newTestApp()
	a.settings.LauncherVSCodeCommand = "reindex"
	a.settings.LauncherForkCommand = "重建索引"
	if got := a.vscodeCommand(); got != defaultVSCodeCommand {
		t.Errorf("VS Code 触发词冲突时应退回 %q，实际 %q", defaultVSCodeCommand, got)
	}
	if got := a.forkCommand(); got != defaultForkCommand {
		t.Errorf("Fork 触发词冲突时应退回 %q，实际 %q", defaultForkCommand, got)
	}
}

// 启动器里的重建命令应只显示一条操作行，执行后清空查询并回到搜索框。
func TestLauncherReindexCommand(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	for _, q := range []string{"reindex", "REINDEX", "rei", "index", "重建", "索引"} {
		s.query = q
		s.rebuildResults()
		if len(s.results) == 0 || s.results[0].kind != launcherKindCommand || s.results[0].command != cmdReindex {
			t.Fatalf("输入 %q 应模糊匹配到重建索引命令，实际 %+v", q, s.results)
		}
	}

	s.query = "reindex"
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)
	if !tt.HasText("重建索引") {
		t.Errorf("浮窗应展示重建索引操作，实际文本：%q", tt.Texts())
	}
	if !tt.HasText("↵") || !tt.HasText("执行") || !tt.HasText("Esc") || !tt.HasText("关闭") {
		t.Errorf("底部应显示执行提示，实际文本：%q", tt.Texts())
	}

	s.activate(0)
	if s.query != "" {
		t.Errorf("执行重建后应清空查询，实际 %q", s.query)
	}
}

func TestLauncherEmptyQueryHints(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	s.app.settings.ImageCompress.Enabled = true
	registerDiff(t, s.app)
	s.app.settings.ImageCompress.Command = "zipimg"
	s.app.settings.TranslationEnabled = true
	s.app.settings.Hotkeys.Translate = "Alt+D"
	tt := ui.NewTester(s.view, launcherWidth, s.desiredHeight())

	if tt.HasText("Visual Studio Code") || tt.HasText("Code Runner") || tt.HasText("report.pdf") {
		t.Errorf("空查询不应显示结果，实际文本：%q", tt.Texts())
	}
	for _, label := range []string{"触发词", "zipimg", "diff", "常用快捷键", "Esc"} {
		if !tt.HasText(label) {
			t.Errorf("缺少提示 %s: %v", label, tt.Texts())
		}
	}
	if tt.HasText("试试") || tt.HasText("reindex") {
		t.Errorf("空查询不应提示内置命令，实际文本：%q", tt.Texts())
	}
	if tt.HasText("退出") || tt.HasText("打开设置") {
		t.Errorf("空态不应提示低频命令，实际文本：%q", tt.Texts())
	}
	if err := tt.Click("填入文件对比触发词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.query != "diff" || tt.HasText("常用快捷键") {
		t.Fatalf("填入失败 %q", s.query)
	}
	tt.Type("x")
	if s.query != "diffx" {
		t.Fatalf("未能继续输入 %q", s.query)
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if !tt.HasText("zipimg") {
		t.Fatalf("清空后应恢复提示 %v", tt.Texts())
	}
	s.app.settings.ImageCompress.Enabled = false
	s.app.settings.TranslationEnabled = false
	s.app.settings.ScreenshotEnabled = false
	tt.Frame()
	if tt.HasText("zipimg") || tt.HasText("常用快捷键") || !tt.HasText("diff") {
		t.Fatal("提示区未跟随功能开关更新")
	}

}

func TestLauncherPlanHeight(t *testing.T) {
	expanded := launcherHeaderHeight + launcherFooterHeight + launcherListPadding + launcherRowHeight
	taller := expanded + launcherRowHeight
	cases := []struct {
		name                   string
		applied, pending, want int
		visible                bool
		wantAction             heightAction
	}{
		{"还没应用过高度时立即生效", 0, 0, expanded, true, heightApplyImmediate},
		{"窗口隐藏时立即生效", expanded, 0, taller, false, heightApplyImmediate},
		{"出现结果区立即生效", launcherHeaderHeight, 0, expanded, true, heightApplyImmediate},
		{"收起结果区立即生效", expanded, 0, launcherHeaderHeight, true, heightApplyImmediate},
		{"结果变多时合并", expanded, 0, taller, true, heightApplyDeferred},
		{"结果变少时合并", taller, 0, expanded, true, heightApplyDeferred},
		{"高度已经一致时跳过", expanded, 0, expanded, true, heightSkip},
		{"已有挂起目标时跳过", expanded, taller, taller, true, heightSkip},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := planHeight(launcherHeaderHeight, tc.applied, tc.pending, tc.want, tc.visible); got != tc.wantAction {
				t.Errorf("planHeight(%d, %d, %d, visible=%v) = %v，期望 %v",
					tc.applied, tc.pending, tc.want, tc.visible, got, tc.wantAction)
			}
		})
	}
}

func TestLauncherDesiredHeight(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	if got, want := s.desiredHeight(), s.app.launcherHints().height(); got != want {
		t.Errorf("空查询应包含提示区，高度 %d，实际 %d", want, got)
	}

	s.query = "x"
	s.results = nil
	if got, want := s.desiredHeight(), launcherHeaderHeight+launcherFooterHeight+launcherEmptyHeight; got != want {
		t.Errorf("无结果时应为 %d，实际 %d", want, got)
	}

	s.results = make([]launcherItem, 1)
	if got, want := s.desiredHeight(), launcherHeaderHeight+launcherFooterHeight+launcherListPadding+launcherRowHeight; got != want {
		t.Errorf("单条结果时应为 %d，实际 %d", want, got)
	}

	s.results = make([]launcherItem, launcherMaxResults)
	if got, want := s.desiredHeight(), launcherHeaderHeight+launcherFooterHeight+launcherListPadding+launcherMaxResults*launcherRowHeight; got != want {
		t.Errorf("最大结果数时应为 %d，实际 %d", want, got)
	}

	s.results = make([]launcherItem, launcherMaxResults+2)
	if got := s.desiredHeight(); got != launcherHeight {
		t.Errorf("超过最大结果数时应封顶为 %d，实际 %d", launcherHeight, got)
	}
}

func TestLauncherFilterFollowsQuery(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)

	s.query = "report"
	s.rebuildResults()
	tt.Frame()
	if !tt.HasText("report.pdf") {
		t.Fatalf("应显示文件结果，实际文本：%q", tt.Texts())
	}
	if tt.HasText("Code Runner") {
		t.Errorf("不匹配的应用不应显示：%q", tt.Texts())
	}
}

func TestLauncherKeyboardSelectAndOpen(t *testing.T) {
	s, launched, _ := newTestLauncherSession()
	s.query = "code"
	s.rebuildResults()
	if len(s.results) < 2 {
		t.Fatalf("应至少有两个匹配结果，实际 %d", len(s.results))
	}

	if !s.handleTextKey(ui.KeyDown, 0) {
		t.Fatal("Down 键应被消费")
	}
	if s.selected != 1 {
		t.Fatalf("Down 后应选中第二项，实际 %d", s.selected)
	}
	if !s.handleTextKey(ui.KeyDown, 0) {
		t.Fatal("Down 键应被消费")
	}
	if s.selected != 1 {
		t.Fatalf("末尾继续 Down 不应越界，实际 %d", s.selected)
	}
	if !s.handleTextKey(ui.KeyUp, 0) {
		t.Fatal("Up 键应被消费")
	}
	if s.selected != 0 {
		t.Fatalf("Up 后应回到第一项，实际 %d", s.selected)
	}

	if !s.handleTextKey(ui.KeyEnter, 0) {
		t.Fatal("Enter 应被消费")
	}
	if *launched != s.results[0].app.Name {
		t.Fatalf("应打开选中应用 %q，实际 %q", s.results[0].app.Name, *launched)
	}
}

func TestLauncherQuickOpen(t *testing.T) {
	s, launched, _ := newTestLauncherSession()
	s.query = "code"
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, s.desiredHeight())
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if *launched != "Visual Studio Code" || s.query != "code" {
		t.Fatalf("数字快捷键应直接打开第二项且不改写查询，实际 %q %q", *launched, s.query)
	}
	if s.handleTextKey(ui.Key8, ui.Cmd) || s.handleTextKey(ui.Key1, ui.Cmd|ui.Shift) || s.handleTextKey(ui.Key2, 0) {
		t.Error("不应处理越界数字或其他组合键")
	}
	s.query = "settings"
	s.rebuildResults()
	if s.handleTextKey(ui.Key1, ui.Cmd) {
		t.Error("数字键不能执行内置命令")
	}
	p, opened := newTestProjectLauncher()
	p.query = "code "
	p.rebuildResults()
	if !p.handleTextKey(ui.Key2, ui.Cmd) || *opened != "/projects/beta" {
		t.Errorf("应使用对应工具打开第二个项目，实际 %q", *opened)
	}
}

func TestLauncherImageCompressCompletes(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	s.app.settings.ImageCompress.Enabled = true
	s.app.settings.ImageCompress.Command = "tiny"
	s.query = "ti"
	s.rebuildResults()
	s.handleTextKey(ui.KeyEnter, 0)
	if s.query != "tiny " || len(s.results) == 0 || s.results[0].action != launcherActionImageCompress {
		t.Fatalf("补全后应保留可执行的图片压缩入口：%q %v", s.query, s.results)
	}
}

func TestLauncherSwitchProjectSource(t *testing.T) {
	s, _ := newTestProjectLauncher()
	s.projectsLoading = true
	gen := s.projectGen
	s.ensureProjects(launcherProjectSource{id: "fork", folders: []string{"/repos"}})
	if len(s.projects) != 0 || s.projectGen == gen || s.projectsLoaded {
		t.Fatal("新工具开始扫描前必须撤掉旧项目并作废旧请求")
	}
	gen = s.projectGen
	s.projectsLoading = true
	s.ensureProjects(launcherProjectSource{id: "trae"})
	if s.projectGen == gen || !s.projectsLoaded || s.projectsLoading {
		t.Fatal("切到未配置目录的工具也应作废在途扫描")
	}
}

func TestLauncherOpensFile(t *testing.T) {
	s, _, opened := newTestLauncherSession()
	s.query = "report"
	s.rebuildResults()
	if len(s.results) != 1 {
		t.Fatalf("应只匹配一个文件，实际 %d", len(s.results))
	}
	if !s.handleTextKey(ui.KeyEnter, 0) {
		t.Fatal("Enter 应被消费")
	}
	if *opened != "/Users/me/Documents/report.pdf" {
		t.Fatalf("应打开文件路径，实际 %q", *opened)
	}
}

func TestLauncherEscapeAndNilWindow(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	if !s.handleTextKey(ui.KeyEscape, 0) {
		t.Fatal("Esc 应被消费")
	}
	s.hide() // 测试没有窗口，不应 panic
}

func TestLauncherDisabledSourcesHint(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	s.app.settings.LauncherSearchApps = false
	s.app.settings.LauncherSearchFiles = false
	s.query = "x"
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)
	if !tt.HasText("未启用任何搜索源") {
		t.Fatalf("两个搜索源都关闭时应显示引导，实际文本：%q", tt.Texts())
	}
	s.app.section = "settings"
	tt.Key(0, ui.KeyEnter)
	if s.app.section != "overview" {
		t.Fatal("回车应回到功能中心")
	}
}

func TestLauncherSettingsPageHasNoSaveButton(t *testing.T) {
	a := newSourceTestApp()
	a.settings.Hotkeys.Launcher = "Alt+Space"
	tt := ui.NewTester(a.view, 980, 900)

	// 启动项卡片和唤起快捷键都收进功能中心，不再有独立启动器页。
	for _, want := range []string{"应用搜索", "文件搜索", "网页搜索", "Fork 快速打开", "内置命令"} {
		if !tt.HasText(want) {
			t.Fatalf("功能中心应显示启动项 %q，实际文本：%q", want, tt.Texts())
		}
	}
	if tt.HasText("保存启动器设置") {
		t.Error("启动器配置不应显示保存按钮")
	}

	// 「调整」打开启动器快捷键弹窗，同样没有保存按钮。
	if err := tt.Click("调整"); err != nil {
		t.Fatalf("点击“调整”失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("启动器快捷键") || !tt.HasText("快捷键") {
		t.Fatalf("快捷键弹窗应显示录制控件，实际文本：%q", tt.Texts())
	}
	if tt.HasText("保存启动器设置") {
		t.Error("快捷键弹窗不应显示保存按钮")
	}
}

func newTestProjectLauncher() (*launcherSession, *string) {
	s, _, _ := newTestLauncherSession()
	s.app.settings.LauncherVSCodeEnabled = true
	s.app.settings.LauncherVSCodeCommand = "code"
	s.app.settings.LauncherVSCodeFolders = []string{"/projects"}
	s.projects = []launcherProjectEntry{
		{path: "/projects/alpha", name: "Alpha", root: "/projects",
			nameLower: "alpha", pathLower: "/projects/alpha"},
		{path: "/projects/beta", name: "Beta", root: "/projects",
			nameLower: "beta", pathLower: "/projects/beta"},
	}
	s.projectsLoaded = true
	s.projectRootsSig = "vscode\x00" + strings.Join(normalizeProjectFolders(s.app.settings.LauncherVSCodeFolders), "\x00")
	launched := ""
	s.launchProject = func(path string) error {
		launched = path
		return nil
	}
	return s, &launched
}

func TestLauncherProjectMode(t *testing.T) {
	s, launched := newTestProjectLauncher()

	s.query = "code "
	s.rebuildResults()
	if len(s.results) != 2 {
		t.Fatalf("code + 空格应列出全部项目，实际 %d 条：%+v", len(s.results), s.results)
	}
	if s.results[0].kind != launcherKindProject {
		t.Errorf("结果类型应为项目：%+v", s.results[0])
	}

	s.query = "code bet"
	s.rebuildResults()
	if len(s.results) != 1 || s.results[0].title != "Beta" {
		t.Fatalf("应只匹配 Beta：%+v", s.results)
	}
	if !s.handleTextKey(ui.KeyEnter, 0) {
		t.Fatal("Enter 应被消费")
	}
	if *launched != "/projects/beta" {
		t.Fatalf("应用 VSCode 打开 /projects/beta，实际 %q", *launched)
	}
}

// 输入触发词前缀时先给提示行，回车进入项目模式；之后继续输入仍留在项目模式。
func TestLauncherProjectPrefixPrompt(t *testing.T) {
	s, _ := newTestProjectLauncher()
	s.query = "co"
	s.rebuildResults()
	if len(s.results) == 0 || s.results[0].kind != launcherKindAction ||
		s.results[0].action != launcherActionProject || s.results[0].project != "vscode" {
		t.Fatalf("输入触发词前缀应显示项目提示行，实际 %+v", s.results)
	}
	s.activate(0)
	if s.query != "code " {
		t.Fatalf("回车后输入框应补全为完整命令，实际 %q", s.query)
	}
	if s.projectSource != "vscode" || len(s.results) != 2 {
		t.Fatalf("回车后应进入项目模式并列出全部项目，实际 source=%q results=%+v", s.projectSource, s.results)
	}
	s.query = "co bet"
	s.rebuildResults()
	if len(s.results) != 1 || s.results[0].title != "Beta" {
		t.Fatalf("触发词前缀 + 查询词应匹配项目，实际 %+v", s.results)
	}
}

// 从提示行回车后，输入框应补全成完整触发词，而不是保留输入的前缀。
func TestLauncherProjectPromptCompletesCommand(t *testing.T) {
	s, _ := newTestProjectLauncher()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)
	tt.Frame()
	tt.Type("cod")
	tt.Frame()
	if !tt.HasText("搜索 VS Code 项目") {
		t.Fatalf("输入前缀应显示项目提示行，实际文本：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if s.query != "code " {
		t.Fatalf("回车后输入框应补全为完整命令，实际 %q", s.query)
	}
	if !tt.HasText("Alpha") || !tt.HasText("Beta") {
		t.Fatalf("回车后应列出全部项目，实际文本：%q", tt.Texts())
	}
	// 补全后光标应在末尾，继续输入直接接在命令后面。
	tt.Type("x")
	tt.Frame()
	if s.query != "code x" {
		t.Fatalf("补全后继续输入应接在末尾，实际 %q", s.query)
	}
}

func TestLauncherProjectModeRequiresSpace(t *testing.T) {
	s, _ := newTestProjectLauncher()
	s.query = "code"
	s.rebuildResults()
	if _, _, ok := s.projectQuery(); ok {
		t.Fatal("没有空格时不应进入项目模式")
	}
	for _, item := range s.results {
		if item.kind == launcherKindProject {
			t.Errorf("普通搜索不应返回项目：%+v", item)
		}
	}
}

func TestLauncherProjectModeEmptyHint(t *testing.T) {
	s, _ := newTestProjectLauncher()
	s.app.settings.LauncherVSCodeFolders = nil
	s.projectRootsSig = ""
	s.projectsLoaded = false
	s.query = "code "
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, launcherHeight)
	if !tt.HasText("还没有配置项目文件夹") {
		t.Fatalf("没有配置文件夹时应显示引导，实际文本：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if s.app.featureModal != "vscode" {
		t.Fatalf("应打开 VS Code 项目设置，实际 %q", s.app.featureModal)
	}
}

func TestLauncherNoMatchDoesNotOpenSettings(t *testing.T) {
	s, _ := newTestProjectLauncher()
	s.query = "code missing"
	s.rebuildResults()
	tt := ui.NewTester(s.view, launcherWidth, s.desiredHeight())
	tt.Key(0, ui.KeyEnter)
	if s.app.featureModal != "" || tt.HasText("↵") {
		t.Fatal("正常无匹配时不应显示回车提示或打开设置")
	}
}

// 启动项开关打开但检测失败时，折叠状态也要能看到「未生效」。
func TestLauncherSourceBadge(t *testing.T) {
	a := newSourceTestApp()
	a.settings.LauncherForkEnabled = true
	a.section = "launcher"
	a.fork = forkState{checked: true, err: "未检测到 Fork，请确认已安装 Fork 应用"}

	tt := ui.NewTester(a.view, 1080, 900)
	tt.Frame()
	if !tt.HasText("未生效") {
		t.Fatalf("Fork 检测失败时卡片应显示未生效，实际文本：%q", tt.Texts())
	}

	a.fork = forkState{checked: true, effective: "/usr/local/bin/fork"}
	tt.Frame()
	if tt.HasText("未生效") {
		t.Errorf("检测成功后不应显示未生效，实际文本：%q", tt.Texts())
	}
	if !tt.HasText("未配置文件夹") {
		t.Errorf("检测成功但没有项目文件夹时应提示未配置，实际文本：%q", tt.Texts())
	}

	a.settings.LauncherForkFolders = []string{"/projects"}
	tt.Frame()
	if tt.HasText("未配置文件夹") || tt.HasText("未生效") {
		t.Errorf("检测成功且已配置文件夹后不应显示提示，实际文本：%q", tt.Texts())
	}
}

func TestLauncherVSCodeSettingsVisible(t *testing.T) {
	a := newSourceTestApp()
	a.settings.LauncherVSCodeEnabled = true
	a.settings.LauncherVSCodeCommand = "code"
	a.settings.LauncherVSCodeFolders = []string{"/projects"}

	// 启动项卡片收在功能中心、位于功能卡网格下方，窗口要给足高度才点得到。
	tt := ui.NewTester(a.view, 1080, 1700)
	// 卡片上只有齿轮和开关，配置内容收在弹框里。
	for _, want := range []string{"VS Code 快速打开", "应用搜索", "文件搜索"} {
		if !tt.HasText(want) {
			t.Errorf("功能中心应显示 %q，实际文本：%q", want, tt.Texts())
		}
	}
	if tt.HasText("项目文件夹") {
		t.Errorf("未展开时不应显示 VSCode 配置，实际文本：%q", tt.Texts())
	}

	// 点齿轮打开设置弹框，露出命令与项目文件夹配置。
	if err := tt.Click("VS Code 快速打开设置"); err != nil {
		t.Fatalf("点击 VSCode 启动项行失败：%v", err)
	}
	for _, want := range []string{"触发词", "项目文件夹", "/projects"} {
		if !tt.HasText(want) {
			t.Errorf("打开后应显示 %q，实际文本：%q", want, tt.Texts())
		}
	}
	if tt.HasText("保存启动器设置") {
		t.Error("启动器配置不应显示保存按钮")
	}
}

func TestCommandsNavigation(t *testing.T) {
	a := newTestApp()
	// 欢迎卡文案里也提到命令，先完成引导收掉它，避免干扰断言。
	a.settings.HasCompletedOnboarding = true
	tt := ui.NewTester(a.view, 1080, 1400)

	if !tt.HasText("内置命令") {
		t.Fatalf("侧栏应有内置命令，实际文本：%q", tt.Texts())
	}
	if tt.HasText("重新枚举已安装应用并重建文件索引") {
		t.Error("功能中心不应显示命令列表")
	}
	if err := tt.Click("内置命令"); err != nil {
		t.Fatalf("打开内置命令失败：%v", err)
	}
	tt.Frame()
	for _, want := range []string{"重新枚举已安装应用并重建文件索引", "从 GitHub Release 检查并安装新版本", "关闭应用，截图与翻译快捷键随之停止"} {
		if !tt.HasText(want) {
			t.Errorf("打开后应显示 %q，实际文本：%q", want, tt.Texts())
		}
	}

	if err := tt.Click("功能中心"); err != nil {
		t.Fatalf("返回功能中心失败：%v", err)
	}
	tt.Frame()
	if tt.HasText("重新枚举已安装应用并重建文件索引") {
		t.Error("返回后不应显示命令列表")
	}
}

func TestLauncherLastResultFits(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	s.query = "report"
	for i := 0; i < launcherMaxResults; i++ {
		name := fmt.Sprintf("report-%d.pdf", i)
		s.results = append(s.results, launcherItem{kind: launcherKindFile, title: name, path: "/Documents/" + name, subtitle: "/Documents/" + name})
	}
	s.selected = launcherMaxResults - 1
	tt := ui.NewTester(s.view, launcherWidth, s.desiredHeight())
	for _, light := range []bool{false, true} {
		s.app.settings.LightTheme = light
		tt.Frame()
		r, ok := tt.Find(s.results[s.selected].subtitle)
		if !ok || r.Y+r.H > float32(s.desiredHeight()-launcherFooterHeight) {
			t.Fatalf("最后一条结果未完整显示，浅色 %v，位置 %v", light, r)
		}
	}
}
