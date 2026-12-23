package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 检查列数、每列起点和最后一行宽度，避免末行单卡拉满。
func TestHomeFeatureCardsEqualWidth(t *testing.T) {
	for _, w := range []int{900, 1080} {
		a := newTestApp()
		a.settings.HasCompletedOnboarding = true
		tt := ui.NewTester(a.view, w, 1500)
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatal("无渲染图像")
		}
		cols := 3
		if w == 900 {
			cols = 2
		}
		var start, width int
		for i, title := range []string{"划词翻译", "截图标注", "图片压缩", "文件对比", "网页搜索", "应用搜索", "文件搜索", "VS Code 快速打开", "Trae 快速打开", "Fork 快速打开"} {
			r, ok := tt.Find(title)
			if !ok {
				t.Fatalf("找不到 %q", title)
			}
			x, y := int(r.X), int(r.Y)-3
			color := img.RGBAAt(x, y)
			left, right := x, x
			for left > 0 && img.RGBAAt(left-1, y) == color {
				left--
			}
			for right < w && img.RGBAAt(right, y) == color {
				right++
			}
			if i == 0 {
				start, width = left, right-left
			}
			if right-left < 160 || right-left < width-1 || right-left > width+1 || (i%cols == 0) != (start == left) {
				t.Errorf("%d 窗口 %s 边界 [%d,%d)，首卡起点 %d 宽 %d", w, title, left, right, start, width)
			}
		}
	}
}

func TestModalProviderRows(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := newTestApp()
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
