package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHomeFeatureRows(t *testing.T) {
	for _, w := range []int{900, 1080} {
		a := newTestApp()
		registerDiff(t, a)
		a.settings.HasCompletedOnboarding = true
		a.settings.LauncherForkEnabled = false
		a.settings.LauncherVSCodeCommand = "myeditor"
		tt := ui.NewTester(a.view, w, 1200)
		tt.Frame()
		if tt.HasText("文件搜索") {
			t.Fatal("功能中心不应展示文件搜索")
		}
		var prev ui.Rect
		for _, title := range []string{"划词翻译", "VS Code 快速打开", "Trae 快速打开", "Fork 快速打开", "文件对比", "网页搜索", "应用搜索", "AI 快问", "截图标注", "图片压缩"} {
			r, ok := tt.Find(title)
			if !ok || prev.W > 0 && (prev.X != r.X || r.Y <= prev.Y+prev.H) {
				t.Fatalf("%d 窗口功能行错位 %s %v", w, title, r)
			}
			prev = r
		}
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		click("已启用")
		if tt.HasText("Fork 快速打开") {
			t.Fatal("不应显示已关闭功能")
		}
		click("开发")
		if !tt.HasText("文件对比") || tt.HasText("Fork 快速打开") {
			t.Fatal("分类筛选失败")
		}
		click("全部")
		click("折叠或展开效率")
		if tt.HasText("Fork 快速打开") {
			t.Fatal("折叠失败")
		}
		click("搜索功能")
		tt.Type("MYEDITOR")
		tt.Frame()
		if !tt.HasText("VS Code 快速打开") || tt.HasText("文件对比") {
			t.Fatalf("触发词筛选失败 %v", tt.Texts())
		}
		a.featureQuery = ""
		tt.Frame()
		if tt.HasText("VS Code 快速打开") {
			t.Fatal("未恢复折叠状态")
		}
	}
}

func TestModalProviderRows(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := newTestApp()
		registerDiff(t, a)
		a.settings.LightTheme = light
		a.settings.HasCompletedOnboarding = true
		a.featureModal = "translate"
		tt := ui.NewTester(a.view, 900, 640)
		tt.Frame()
		var first, last ui.Rect
		for i, p := range a.providers {
			r, ok := tt.Find(p.Name)
			if !ok {
				t.Fatalf("找不到服务 %s", p.Name)
			}
			if i == 0 {
				first = r
			} else if r.X != first.X || r.Y <= last.Y+last.H {
				t.Errorf("翻译服务未纵向对齐 %s %v", p.Name, r)
			}
			last = r
		}
		action, ok := tt.Find("翻译剪贴板")
		if !ok || action.Y <= last.Y+last.H || action.X <= first.X || action.Y+action.H > 640 {
			t.Errorf("底部操作位置异常 %v", action)
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestLongFeatureModalClose(t *testing.T) {
	for _, id := range []string{"websearch", "vscode"} {
		a := newTestApp()
		registerDiff(t, a)
		a.featureModal = id
		a.settings.LauncherWebSearchEnabled = true
		a.settings.LauncherVSCodeEnabled = true
		for i := 0; i < 24; i++ {
			name := fmt.Sprintf("demo%d", i)
			a.settings.LauncherVSCodeFolders = append(a.settings.LauncherVSCodeFolders, "~/"+name)
			a.settings.LauncherWebSearchEngines = append(a.settings.LauncherWebSearchEngines, LauncherSearchEngine{ID: name, Name: name, Command: name})
		}
		tt := ui.NewTester(a.view, 900, 640)
		tt.Frame()
		tt.Scroll(450, 320, 0, 340)
		tt.Frame()
		if err := tt.Click("关闭 " + homeFeatureTitle(id)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.featureModal != "" {
			t.Fatalf("%s 滚动后无法关闭", id)
		}
	}
}
