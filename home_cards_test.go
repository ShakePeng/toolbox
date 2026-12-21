package main

import (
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
		for i, title := range []string{"划词翻译", "截图标注", "图片压缩", "网页搜索", "应用搜索", "文件搜索", "VS Code 快速打开", "Trae 快速打开", "Fork 快速打开"} {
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

// 划词翻译设置弹框里的服务商网格一行三张卡片：默认三个 provider
// 应挤满一行，卡片等宽（浅色主题，卡片 #f7f8fa）。
func TestModalProviderCardsEqualWidth(t *testing.T) {
	a := newTestApp()
	a.settings.HasCompletedOnboarding = true
	a.settings.LightTheme = true
	tt := ui.NewTester(a.view, 1080, 900)
	if err := tt.Click("划词翻译设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Skip("无渲染图像")
	}

	isCard := func(x, y int) bool {
		c := img.RGBAAt(x, y)
		return c.R == 247 && c.G == 248 && c.B == 250 && c.A == 255
	}
	segs := func(y int) [][2]int {
		var out [][2]int
		start := -1
		for x := 0; x < 1080; x++ {
			if isCard(x, y) {
				if start < 0 {
					start = x
				}
			} else if start >= 0 {
				if x-start > 100 {
					out = append(out, [2]int{start, x})
				}
				start = -1
			}
		}
		if start >= 0 && 1080-start > 100 {
			out = append(out, [2]int{start, 1080})
		}
		return out
	}
	cardRow := func(title string) [][2]int {
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("找不到 %q", title)
		}
		// providerCard 顶部是 icon 行，标题行往上找到的第一个卡片背景段即可。
		for dy := -4; dy > -20; dy -= 2 {
			if s := segs(int(r.Y) + dy); len(s) > 0 {
				return s
			}
		}
		return nil
	}

	// 三个 provider（百度/Google/AI）应在一行内三等分。
	row := cardRow("百度翻译")
	if len(row) != 3 {
		t.Fatalf("服务商应一行三张卡片，实际 %v", row)
	}
	widths := make([]int, len(row))
	for i, s := range row {
		widths[i] = s[1] - s[0]
		// 像素扫描受边缘抗锯齿影响，允许 1px 误差。
		if widths[i] != widths[0] && abs(widths[i]-widths[0]) > 1 {
			t.Errorf("三张卡片应等宽：第 %d 张宽 %dpx，首张 %dpx", i, widths[i], widths[0])
		}
	}
	// 卡片间应有 gap（10~20px），不能粘连或重叠。
	for i := 1; i < len(row); i++ {
		gap := row[i][0] - row[i-1][1]
		if gap < 8 || gap > 24 {
			t.Errorf("卡片 %d 与前一张间距 %dpx 异常（应约 14px）", i, gap)
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
