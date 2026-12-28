//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 翻译浮窗采用极简聚焦布局：单行语言流向顶栏、可展开原文条、
// 无边框分割线译文流（左侧品牌色竖条）与轻量按键提示底栏。
const (
	translationWidth     = 380
	translationHeight    = 260
	translationMinHeight = 160
	translationMaxHeight = 560
)

type translationSession struct {
	app *app
	win *mygo.Window

	// source 是当前翻译的原文；sourceEdit 是编辑框里的工作副本。
	source         string
	sourceEdit     string
	sourceExpanded bool
	editing        bool

	// pref 是用户在浮窗里选的目标语言偏好（auto 等），
	// target 是按原文自动判断后真正使用的语言代码。
	pref   string
	target string

	results []translationResult
	notice  string
	// noticeSuccess 让“译文已复制”用绿色提示，其余提示用红色。
	noticeSuccess bool

	targetMenu bool

	// reqID 用来丢弃过期请求：连续划词时只让最后一次的结果上屏。
	reqID  int
	cancel context.CancelFunc
	ctx    context.Context
	cache  []translationEntry
	closed bool

	editor ui.Handle
}

func newTranslationSession(a *app) *translationSession {
	s := &translationSession{app: a}
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "划词翻译",
		Width:             translationWidth,
		Height:            translationHeight,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		Panel:             true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		Content:           ui.View(s.view),
	})
	hideNativeWindowBorder(s.win.NativeHandle())
	s.win.OnBlur(func() {
		// 应用退出过程中不再拦焦点，交给系统关闭窗口。
		if s.app.quitting {
			return
		}
		s.hide()
	})
	s.win.OnClose(func(e *mygo.CloseEvent) {
		if s.app.quitting {
			s.stopRequests()
			s.closed = true
			return
		}
		e.PreventDefault()
		s.hide()
	})
	return s
}

// translate 展示浮窗并开始一次新的翻译。
func (s *translationSession) translate(text, pref string) {
	s.source = text
	s.sourceEdit = text
	s.sourceExpanded = false
	s.pref = pref
	s.target = resolveTargetLang(pref, text)
	s.editing = false
	s.targetMenu = false
	s.notice = ""
	s.noticeSuccess = false

	s.startRequests()
	s.present()
}

// present 在窗口已显示时只重绘，避免重新定位或抢走编辑框焦点。
func (s *translationSession) present() {
	if s.win.IsVisible() {
		s.refresh()
		return
	}
	s.show()
}

// showNotice 在浮窗里展示一条失败原因。allowEdit 为 true 时直接进入
// 原文编辑态，用户可以手动输入要翻译的内容。
func (s *translationSession) showNotice(msg string, allowEdit bool) {
	s.stopRequests()
	s.source = ""
	s.sourceEdit = ""
	s.sourceExpanded = false
	s.pref = s.app.settings.TargetLang
	s.target = ""
	s.results = nil
	s.notice = msg
	s.noticeSuccess = false
	s.editing = allowEdit
	s.targetMenu = false

	s.fitHeight()
	s.refresh()
	s.present()
	if allowEdit {
		// 等浮窗显示、编辑框建好之后再抢焦点。
		time.AfterFunc(120*time.Millisecond, func() { s.editor.Focus() })
	}
}

// startRequests 为当前原文并发请求所有已启用的服务。
// 每张译文行独立更新，先完成的服务先显示。
func (s *translationSession) startRequests() {
	s.stopRequests()
	s.ctx, s.cancel = context.WithCancel(context.Background())
	usable := translationProviders(s.app.resolvedProviders())
	s.results = make([]translationResult, len(usable))
	for i, p := range usable {
		s.request(i, p, false)
	}
	s.fitHeight()
	s.refresh()
}

func (s *translationSession) stopRequests() {
	s.reqID++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// 缓存仅在浮窗会话内使用，按模型、供应商及凭据隔离，不保留原文和密钥。
type translationKey struct {
	supplier, base, model, target string
	keyHash, sourceHash           [32]byte
}

type translationEntry struct {
	key     translationKey
	text    string
	expires time.Time
}

func (s *translationSession) cached(key translationKey) string {
	for _, entry := range s.cache {
		if entry.key == key && time.Now().Before(entry.expires) {
			return entry.text
		}
	}
	return ""
}

func (s *translationSession) remember(key translationKey, r translationResult) {
	if r.Kind != "openai-compatible" || r.Err != "" || r.Loading || r.Text == "" || len(r.Text) > 16384 {
		return
	}
	now := time.Now()
	kept := s.cache[:0]
	for _, entry := range s.cache {
		if entry.key != key && now.Before(entry.expires) {
			kept = append(kept, entry)
		}
	}
	if len(kept) >= 32 {
		kept = kept[1:]
	}
	s.cache = append(kept, translationEntry{key, r.Text, now.Add(10 * time.Minute)})
}

func (s *translationSession) request(i int, p Provider, retry bool) {
	text, target := s.source, s.target
	r := translationResult{ProviderID: p.ID, Name: p.Name, Kind: p.Kind, Model: p.Model, Loading: true}
	var key translationKey
	if p.Kind == "openai-compatible" {
		key = translationKey{p.SupplierID, p.BaseURL, p.Model, target, sha256.Sum256([]byte(p.Credentials["apiKey"])), sha256.Sum256([]byte(text))}
		if !retry {
			if hit := s.cached(key); hit != "" {
				r.Text, r.Loading, r.Cached = hit, false, true
				s.results[i] = r
				return
			}
		}
	}
	s.results[i] = r
	ctx, id := s.ctx, s.reqID
	go func() {
		result := translateOne(ctx, p, text, target, func(part string) {
			s.win.Update(func() {
				if s.closed || id != s.reqID || !s.results[i].Loading {
					return
				}
				s.results[i].Text = part
				s.fitHeight()
			})
		})
		if ctx.Err() != nil {
			return
		}
		s.win.Update(func() {
			if s.closed || id != s.reqID {
				return
			}
			s.results[i] = result
			s.remember(key, result)
			s.fitHeight()
		})
	}()
}

func (s *translationSession) retry(idx int) {
	if idx < 0 || idx >= len(s.results) || s.results[idx].Loading {
		return
	}
	for _, p := range translationProviders(s.app.resolvedProviders()) {
		if p.ID == s.results[idx].ProviderID {
			s.request(idx, p, true)
			s.fitHeight()
			s.refresh()
			return
		}
	}
}

func (s *translationSession) copyResult(idx int) {
	if idx < 0 || idx >= len(s.results) || s.results[idx].Loading || s.results[idx].Text == "" {
		return
	}
	mygo.Clipboard.WriteText(s.results[idx].Text)
	s.notice = "译文已复制"
	s.noticeSuccess = true
	s.fitHeight()
	s.refresh()
	time.AfterFunc(1800*time.Millisecond, func() {
		s.win.Update(func() {
			if s.closed || s.notice != "译文已复制" {
				return
			}
			s.notice = ""
			s.noticeSuccess = false
			s.fitHeight()
		})
	})
}

func (s *translationSession) firstSuccess() (int, bool) {
	for i, r := range s.results {
		if !r.Loading && r.Err == "" && r.Text != "" {
			return i, true
		}
	}
	return 0, false
}

func (s *translationSession) selectTarget(code string) {
	s.targetMenu = false
	if code == s.pref {
		s.refresh()
		return
	}
	s.pref = code
	if s.source == "" {
		s.refresh()
		return
	}
	s.target = resolveTargetLang(code, s.source)
	s.startRequests()
}

// show 把浮窗放在光标附近，并在贴边时自动翻到另一侧，始终留在工作区内。
func (s *translationSession) show() {
	pt := mygo.Screen.CursorScreenPoint()
	disp := mygo.Screen.DisplayNearestPoint(pt)
	area := disp.WorkArea
	b := s.win.Bounds()
	w, h := b.Width, b.Height
	if w <= 0 {
		w = translationWidth
	}
	if h <= 0 {
		h = translationHeight
	}

	const gap = 16
	x := pt.X + gap
	y := pt.Y + gap
	if x+w > area.X+area.Width {
		x = pt.X - w - gap
	}
	if y+h > area.Y+area.Height {
		y = pt.Y - h - gap
	}
	x = max(area.X, min(x, area.X+max(0, area.Width-w)))
	y = max(area.Y, min(y, area.Y+max(0, area.Height-h)))

	s.win.SetPosition(x, y)
	s.win.Show()
	hideNativeWindowBorder(s.win.NativeHandle())
	s.win.Focus()
}

func (s *translationSession) hide() {
	if s.win == nil || s.closed {
		return
	}
	s.stopRequests()
	s.win.Hide()
}

func (s *translationSession) refresh() {
	if s.win == nil || s.closed {
		return
	}
	s.win.Update(func() {})
}

func (s *translationSession) openSettings() {
	s.hide()
	// 翻译配置收在功能中心的弹框里，这里展开弹框并唤起主窗口。
	s.app.openFeatureModal("translate")
}

// ---------------- 高度估算 ----------------
// 原生 UI 没有网页那样的自动内容高度，这里按行数估算并调整窗口高度；
// 内容超出时由中间区域的 Scroll 兜底。

func (s *translationSession) fitHeight() {
	if s.win == nil {
		return
	}
	s.win.SetSize(translationWidth, s.estimatedHeight())
}

func (s *translationSession) estimatedHeight() int {
	// 窗口上下边框 2 + 顶栏 40 + 底栏 34。
	h := 2 + 40 + 34
	if s.editing {
		h += 126 // 原文编辑区（TextArea 72 + 内边距 + 底部操作栏）
	} else if s.source != "" {
		if s.sourceExpanded {
			h += 18 + estimateLines(s.source)*20
		} else {
			h += 35 // 单行折叠原文条
		}
	}
	if s.notice != "" {
		h += 38 // 内嵌提示条 + 上外边距
	}
	usable := translationProviders(s.app.resolvedProviders())
	if len(usable) == 0 && len(s.results) == 0 {
		h += 86 // 空状态配置引导
	} else if len(s.results) > 0 {
		h += 4 // results 上下留白
		for i, r := range s.results {
			if i > 0 {
				h += 1 // 分隔线
			}
			h += resultRowHeight(r, i == 0)
		}
	}
	return max(translationMinHeight, min(h, translationMaxHeight))
}

func resultRowHeight(r translationResult, primary bool) int {
	if r.Loading && r.Text == "" {
		return 72
	}
	if r.Err != "" {
		return 48 + estimateLines(r.Err)*19
	}
	if r.Text == "" {
		return 64
	}
	lineH := 23
	if primary {
		lineH = 24
	}
	// 上下 padding 24 + 元信息行 20 + 间距 6。
	return 50 + estimateLines(r.Text)*lineH
}

// estimateLines 粗略按“中文 2 个宽度单位、其他 1 个”估算换行后的行数。
func estimateLines(text string) int {
	// 380px 宽扣除左右 padding、左侧竖条与右侧复制按钮后，每行约容纳 34 个单位。
	const unitsPerLine = 34
	lines := 0
	for _, line := range strings.Split(text, "\n") {
		units := 0
		for _, r := range line {
			if unicode.Is(unicode.Han, r) {
				units += 2
			} else {
				units++
			}
		}
		n := (units + unitsPerLine - 1) / unitsPerLine
		if n < 1 {
			n = 1
		}
		lines += n
	}
	if lines < 1 {
		return 1
	}
	return lines
}

// ---------------- 配色辅助 ----------------

func (s *translationSession) subtleSurface() ui.Color {
	if s.app.settings.LightTheme {
		return ui.Hex("#f5f7fa")
	}
	return ui.RGBA(255, 255, 255, 0.035)
}

func (s *translationSession) kbdStyle() (bg, border ui.Color) {
	if s.app.settings.LightTheme {
		return ui.RGBA(15, 23, 42, 0.05), ui.RGBA(15, 23, 42, 0.12)
	}
	return ui.RGBA(255, 255, 255, 0.08), ui.RGBA(255, 255, 255, 0.12)
}

func (s *translationSession) badgeColors(kind string) (bg, fg ui.Color) {
	if s.app.settings.LightTheme {
		switch kind {
		case "baidu":
			return ui.RGBA(41, 50, 225, 0.09), ui.Hex("#2932e1")
		case "google":
			return ui.RGBA(66, 133, 244, 0.10), ui.Hex("#4285f4")
		case "openai-compatible":
			return ui.RGBA(32, 103, 216, 0.10), ui.Hex("#2067d8")
		}
		return colBgSoft, colTextMuted
	}
	switch kind {
	case "baidu":
		return ui.RGBA(77, 93, 255, 0.16), ui.Hex("#8c9bff")
	case "google":
		return ui.RGBA(66, 133, 244, 0.14), ui.Hex("#4285f4")
	case "openai-compatible":
		return ui.RGBA(120, 186, 255, 0.14), ui.Hex("#92caff")
	}
	return colBgSoft, colTextMuted
}

func (s *translationSession) barColor(kind string) ui.Color {
	switch kind {
	case "baidu":
		if s.app.settings.LightTheme {
			return ui.Hex("#3d52f5")
		}
		return ui.Hex("#4f6bff")
	case "google":
		return ui.Hex("#4285f4")
	case "openai-compatible":
		return colAccent
	}
	return colLineStrong
}

func (s *translationSession) noticeColors(success bool) (bg, fg ui.Color) {
	if s.app.settings.LightTheme {
		if success {
			return ui.RGBA(20, 114, 70, 0.08), colSuccess
		}
		return ui.RGBA(201, 42, 42, 0.07), colDanger
	}
	if success {
		return ui.RGBA(74, 222, 128, 0.10), colSuccess
	}
	return ui.RGBA(248, 113, 113, 0.11), colDanger
}

// ---------------- 界面 ----------------

func (s *translationSession) view(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		if s.targetMenu {
			s.targetMenu = false
			return
		}
		s.hide()
	}
	defer s.app.usePalette()()
	ui.Themed(c, s.app.windowTheme()).Fill().Background(ui.Transparent).Children(func() {
		ui.Column(c).Fill().Radius(14).Border(1, colLineStrong).
			Background(colBg).Children(func() {
			s.header(c)
			s.body(c)
			s.footer(c)
		})
		s.targetDropdown(c)
	})
}

func (s *translationSession) sourceLangTag() string {
	for _, r := range s.results {
		if r.Detected != "" {
			return strings.ToUpper(r.Detected)
		}
	}
	if s.target != "" {
		return "AUTO"
	}
	return "自动"
}

func flatBtn(c *ui.Context, key, label string) ui.Element {
	return ui.ButtonBase(c.Key(key)).Label(label).
		Background(ui.Transparent).Cursor(ui.CursorPointer)
}

func (s *translationSession) targetLangTag() string {
	if s.pref == "auto" && s.target != "" {
		return targetShortLabel(s.target)
	}
	return targetShortLabel(s.pref)
}

func (s *translationSession) header(c *ui.Context) {
	ui.Row(c).MinHeight(40).Padding(0, 10).AlignItems(ui.Center).Gap(4).
		BorderWidth(0, 0, 1, 0).BorderColor(colLine).Children(func() {
		trigger := flatBtn(c, "translation-target", "目标语言").
			Height(26).Radius(7).Padding(0, 6)
		trigger.Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.sourceLangTag()).FontSize(12).FontWeight(500).TextColor(colTextMuted)
				ui.Icon(c, icon("arrow-right")).FontSize(12).TextColor(colTextMuted)
				ui.Text(c, s.targetLangTag()).FontSize(12).FontWeight(500).TextColor(colAccentStr)
				ui.Icon(c, icon("chevron-down")).FontSize(11).TextColor(colTextMuted)
			})
		})
		if trigger.Clicked() {
			s.targetMenu = !s.targetMenu
		}

		ui.Spacer(c)

		editLabel := "原文"
		if s.editing {
			editLabel = "收起"
		}
		toggleEdit := flatBtn(c, "translation-toggle-edit", editLabel).
			Height(26).Radius(7).Padding(0, 7)
		toggleEdit.Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("edit")).FontSize(13).TextColor(colTextSoft)
				ui.Text(c, editLabel).FontSize(12).TextColor(colTextSoft)
			})
		})
		if toggleEdit.Clicked() {
			s.editing = !s.editing
			if s.editing {
				s.sourceEdit = s.source
				time.AfterFunc(80*time.Millisecond, func() { s.editor.Focus() })
			}
			s.fitHeight()
			s.refresh()
		}

		s.iconButton(c, "settings", "翻译设置", s.openSettings)
		s.iconButton(c, "close", "关闭", s.hide)
	})
}

func (s *translationSession) iconButton(c *ui.Context, name, label string, fn func()) {
	b := flatBtn(c, "translation-icon-"+label, label).Size(26, 26).
		Center().Radius(7).Padding(0)
	b.Children(func() {
		ui.Icon(c, icon(name)).FontSize(14).TextColor(colTextMuted)
	})
	if b.Clicked() {
		fn()
	}
}

// targetDropdown 是目标语言的下拉菜单，绝对定位在左侧语言流向按钮下方。
func (s *translationSession) targetDropdown(c *ui.Context) {
	if !s.targetMenu {
		return
	}
	ui.Column(c).Absolute().Top(38).Left(10).Width(120).Padding(4).Radius(10).
		Background(colCard).Border(1, colLineStrong).
		Shadow(0, 14, 34, 0, ui.RGBA(0, 0, 0, 0.34)).Gap(2).Children(func() {
		for _, o := range targetLangOptions {
			active := o.Code == s.pref
			textCol, bg := colTextSoft, ui.Transparent
			if active {
				textCol, bg = colAccentStr, colAccentSoft
			}
			b := ui.ButtonBase(c.Key("translation-target-"+o.Code)).Label("目标语言"+o.Label).
				Height(28).Radius(7).Padding(0, 8).Justify(ui.Start).Background(bg).
				Cursor(ui.CursorPointer)
			b.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
					ui.Text(c, o.Label).FontSize(12).TextColor(textCol)
					if active {
						ui.Spacer(c)
						ui.Icon(c, icon("check")).FontSize(12).TextColor(colAccentStr)
					}
				})
			})
			if b.Clicked() {
				s.selectTarget(o.Code)
			}
		}
	})
}

func (s *translationSession) body(c *ui.Context) {
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Gap(0).Children(func() {
			if s.editing {
				s.editorSection(c)
			} else if s.source != "" {
				s.sourcePreview(c)
			}
			s.noticeSection(c)
			s.resultsSection(c)
		})
	})
}

func (s *translationSession) sourcePreview(c *ui.Context) {
	b := ui.ButtonBase(c.Key("translation-source-toggle")).Label("展开或收起原文").
		Padding(8, 14).Radius(0).Justify(ui.Start).Background(s.subtleSurface()).
		BorderWidth(0, 0, 1, 0).BorderColor(colLine).Cursor(ui.CursorPointer)
	b.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			txt := ui.Text(c, s.source).Grow(1).MinWidth(0).FontSize(12).
				TextColor(colTextMuted).LineHeight(1.5)
			if !s.sourceExpanded {
				txt.MaxLines(1)
			}
			if s.sourceExpanded {
				ui.Text(c, "收起").FontSize(12).TextColor(colTextMuted)
			}
		})
	})
	if b.Clicked() {
		s.sourceExpanded = !s.sourceExpanded
		s.fitHeight()
		s.refresh()
	}
}

func (s *translationSession) editorSection(c *ui.Context) {
	ui.Column(c).Padding(10, 14).Background(s.subtleSurface()).
		BorderWidth(0, 0, 1, 0).BorderColor(colLine).Gap(8).Children(func() {
		ui.TextArea(c, &s.sourceEdit).Label("原文").Placeholder("未读取到选中文本，可在这里手动输入…").
			Height(72).Bind(&s.editor)
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, fmt.Sprintf("%d 字符", len([]rune(s.sourceEdit)))).
				FontSize(12).TextColor(colTextMuted)
			ui.Spacer(c)
			cancelBtn := flatBtn(c, "translation-edit-cancel", "取消").
				Height(28).Radius(7).Padding(0, 10)
			cancelBtn.Children(func() {
				ui.Text(c, "取消").FontSize(12).TextColor(colTextSoft)
			})
			if cancelBtn.Clicked() {
				s.editing = false
				s.sourceEdit = s.source
				s.fitHeight()
				s.refresh()
			}
			if translateButton(c, "重新翻译").Clicked() {
				text := strings.TrimSpace(s.sourceEdit)
				if text == "" {
					s.notice = "请选择或输入需要翻译的文本"
					s.noticeSuccess = false
					s.fitHeight()
					s.refresh()
					return
				}
				s.translate(text, s.pref)
			}
		})
	})
}

func translateButton(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c.Key("translation-"+label)).Label(label).
		Height(28).Radius(7).Padding(0, 11).Background(colAccent).Cursor(ui.CursorPointer)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(colPrimaryTxt)
	})
	return b
}

func (s *translationSession) noticeSection(c *ui.Context) {
	if s.notice == "" {
		return
	}
	bg, fg := s.noticeColors(s.noticeSuccess)
	iconName := "alert"
	if s.noticeSuccess {
		iconName = "check"
	}
	ui.Row(c).Margin(8, 12, 0, 12).Padding(6, 10).Radius(8).
		Background(bg).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(13).TextColor(fg)
		ui.Text(c, s.notice).Grow(1).MinWidth(0).FontSize(12).TextColor(fg).LineHeight(1.45)
	})
}

func (s *translationSession) resultsSection(c *ui.Context) {
	usable := translationProviders(s.app.resolvedProviders())
	if len(usable) == 0 && len(s.results) == 0 {
		ui.Row(c).Padding(16, 14).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Icon(c, icon("provider")).FontSize(18).TextColor(colTextMuted)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "还没有可用的翻译服务").FontSize(13).FontWeight(500).TextColor(colText)
				ui.Text(c, "先在功能中心打开翻译设置并启用服务。").FontSize(12).TextColor(colTextMuted)
			})
			if ghostBtn(c, "去配置").Label("去配置").MinHeight(28).Clicked() {
				s.openSettings()
			}
		})
		return
	}

	if len(s.results) == 0 {
		return
	}
	ui.Column(c).Padding(2, 0).Gap(0).Children(func() {
		for i := range s.results {
			s.resultRow(c, i)
		}
	})
}

func (s *translationSession) resultRow(c *ui.Context, idx int) {
	r := s.results[idx]
	primary := idx == 0

	row := ui.Row(c).Padding(12, 14).Gap(10).AlignItems(ui.Start)
	if idx > 0 {
		row.BorderWidth(1, 0, 0, 0).BorderColor(colLine)
	}
	if primary {
		row.Background(s.subtleSurface())
	}

	barCol := s.barColor(r.Kind)
	if r.Err != "" {
		barCol = colDanger
	}
	barOpacity := float32(0.6)
	if primary {
		barOpacity = 1
	}

	row.Children(func() {
		// 左侧 3px 圆角品牌色竖条，替代沉重的卡片外框。
		ui.Box(c).Absolute().Left(0).Top(12).Bottom(12).Width(3).
			Radius(0, 3, 3, 0).Background(barCol).Opacity(barOpacity)

		ui.Column(c).Grow(1).MinWidth(0).Padding(0, 0, 0, 4).Gap(6).Children(func() {
			switch {
			case r.Loading && r.Text == "":
				ui.Row(c).AlignItems(ui.Center).Gap(7).Padding(2, 0).Children(func() {
					ui.Spinner(c)
					ui.Text(c, "翻译中…").FontSize(13).TextColor(colTextMuted)
				})
			case r.Err != "":
				ui.Row(c).AlignItems(ui.Start).Gap(6).Children(func() {
					ui.Icon(c, icon("alert")).FontSize(14).TextColor(colDanger)
					ui.Text(c, r.Err).Grow(1).MinWidth(0).FontSize(12).TextColor(colDanger).LineHeight(1.5)
				})
			case r.Text != "":
				textSize := float32(14)
				textCol := colTextSoft
				if primary {
					textSize = 15
					textCol = colText
				}
				ui.Text(c, r.Text).FontSize(textSize).TextColor(textCol).LineHeight(1.65)
			default:
				ui.Text(c, "等待翻译").FontSize(12).TextColor(colTextMuted)
			}

			// 紧凑的服务来源与元信息行。
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
				if svg := providerIcon(r.Kind); svg != nil {
					bg, fg := s.badgeColors(r.Kind)
					ui.Row(c).Size(16, 16).Radius(4).Center().Background(bg).Children(func() {
						ui.Icon(c, svg).FontSize(11).TextColor(fg)
					})
				}
				ui.Text(c, r.Name).FontSize(12).TextColor(colTextSoft).MaxLines(1)
				if r.Cached {
					ui.Row(c).Padding(1, 5).Radius(4).Background(colAccentSoft).Children(func() {
						ui.Text(c, "缓存命中").FontSize(12).TextColor(colAccentStr)
					})
				} else {
					ui.Text(c, "·").FontSize(12).TextColor(colTextMuted)
					ui.Text(c, s.resultMeta(r)).FontSize(12).TextColor(colTextMuted).MaxLines(1)
				}
				if r.Loading && r.Text != "" {
					ui.Spinner(c)
				}
			})
		})

		// 右侧单操作按钮。
		switch {
		case r.Loading:
		case r.Err != "":
			retryBtn := flatBtn(c, "translation-retry-"+r.ProviderID, "重试"+r.Name).
				Height(26).Radius(7).Padding(0, 7)
			retryBtn.Children(func() {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icon("refresh")).FontSize(12).TextColor(colDanger)
					ui.Text(c, "重试").FontSize(12).TextColor(colDanger)
				})
			})
			if retryBtn.Clicked() {
				s.retry(idx)
			}
		case r.Text != "":
			s.iconButton(c, "copy", "复制"+r.Name, func() { s.copyResult(idx) })
		}
	})
}

func (s *translationSession) resultMeta(r translationResult) string {
	if r.Loading {
		if r.Text != "" {
			return "生成中…"
		}
		return "请求中"
	}
	if r.Err != "" {
		return "失败"
	}
	return fmt.Sprintf("%dms", r.ElapsedMS)
}

func (s *translationSession) footer(c *ui.Context) {
	kbdBg, kbdBorder := s.kbdStyle()
	ui.Row(c).MinHeight(34).Padding(0, 14).AlignItems(ui.Center).Gap(6).
		BorderWidth(1, 0, 0, 0).BorderColor(colLine).Children(func() {
		ui.Row(c).Padding(2, 5).Radius(4).Background(kbdBg).Border(1, kbdBorder).Children(func() {
			ui.Text(c, "Esc").FontSize(12).TextColor(colTextMuted)
		})
		ui.Text(c, "关闭 · 划词即译").FontSize(12).TextColor(colTextMuted).MaxLines(1)
		ui.Spacer(c)
		if idx, ok := s.firstSuccess(); ok {
			copyBtn := flatBtn(c, "translation-copy-first", "复制首选").
				Height(24).Radius(6).Padding(0, 6)
			copyBtn.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icon("copy")).FontSize(12).TextColor(colAccentStr)
					ui.Text(c, "复制首选").FontSize(12).TextColor(colAccentStr)
				})
			})
			if copyBtn.Clicked() {
				s.copyResult(idx)
			}
		}
	})
}

// targetShortLabel 是浮窗里使用的紧凑语言名。
func targetShortLabel(code string) string {
	switch code {
	case "auto":
		return "自动"
	case "zh-CN":
		return "简中"
	case "zh-TW":
		return "繁中"
	case "en":
		return "英语"
	case "ja":
		return "日语"
	case "ko":
		return "韩语"
	}
	return "自动"
}
