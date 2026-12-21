package main

import "github.com/egoist/mygo/ui"

// 默认深色，浅色只在对应窗口的同步构建期间生效。
var (
	colBg         = ui.Hex("#1d2025")
	colBgElevated = ui.Hex("#171a1e")
	colBgSoft     = ui.Hex("#343a42")
	colBgHover    = ui.Hex("#3d454f")
	colLine       = ui.Hex("#363c44")
	colLineStrong = ui.Hex("#505a66")
	colText       = ui.Hex("#f4f7fa")
	colTextSoft   = ui.Hex("#cbd3de")
	colTextMuted  = ui.Hex("#a4b0bf")
	colAccent     = ui.Hex("#78baff")
	colAccentSoft = ui.Hex("#233c57")
	colAccentStr  = ui.Hex("#92caff")
	colDanger     = ui.Hex("#ff8989")
	colSuccess    = ui.Hex("#62dca2")
	colCard       = ui.Hex("#272c32")
	colPrimaryTxt = ui.Hex("#102235")
	shadowCard    = ui.RGBA(0, 0, 0, 0.12)
)

// brandColor 给每个翻译服务一个品牌色。
func brandColor(kind string) ui.Color {
	switch kind {
	case "baidu":
		return ui.Hex("#2932e1")
	case "google":
		return ui.Hex("#4285f4")
	case "openai-compatible":
		// 通用 AI 图标配浅色底，用深灰描边保证对比度。
		return ui.Hex("#2b2c30")
	}
	return colTextMuted
}

func (a *app) windowTheme() *ui.Theme {
	t := ui.DarkTheme()
	if a.settings.LightTheme {
		t = ui.LightTheme()
	}
	t.Background = colBg
	t.Surface = colCard
	t.SurfaceHover = colBgHover
	t.SurfacePressed = colBgSoft
	t.Border = colLine
	t.Text = colText
	t.TextMuted = colTextMuted
	t.Accent = colAccent
	t.InactiveAccent = colAccent
	t.AccentHover = colAccentStr
	t.AccentPressed = colAccent
	t.AccentText = colPrimaryTxt
	t.Danger = colDanger
	t.Success = colSuccess
	t.Selection = ui.RGBA(52, 144, 246, 0.30)
	t.Focus = colAccent
	t.Radius = 10
	t.Spacing = 4
	return t
}

// MyGo 在主线程同步构建窗口。离开视图即恢复色板，避免影响截图工具栏等独立视图。
func (a *app) usePalette() func() {
	if !a.settings.LightTheme {
		return func() {}
	}
	bg, elevated, soft, hover := colBg, colBgElevated, colBgSoft, colBgHover
	line, strong := colLine, colLineStrong
	text, secondary, muted := colText, colTextSoft, colTextMuted
	accent, tint, highlight := colAccent, colAccentSoft, colAccentStr
	danger, success, primary, card, shadow := colDanger, colSuccess, colPrimaryTxt, colCard, shadowCard
	colBg, colBgElevated, colBgSoft, colBgHover = ui.Hex("#ffffff"), ui.Hex("#f1f5fa"), ui.Hex("#eaf0f6"), ui.Hex("#dee7f2")
	colLine, colLineStrong = ui.Hex("#dfe6ee"), ui.Hex("#c2cdda")
	colText, colTextSoft, colTextMuted = ui.Hex("#19273c"), ui.Hex("#42546b"), ui.Hex("#596b81")
	colAccent, colAccentSoft, colAccentStr = ui.Hex("#2067d8"), ui.Hex("#e5efff"), ui.Hex("#185abc")
	colDanger, colSuccess, colPrimaryTxt, colCard, shadowCard = ui.Hex("#c92a2a"), ui.Hex("#147246"), ui.Hex("#ffffff"), ui.Hex("#f7f8fa"), ui.RGBA(0, 0, 0, 0.06)
	return func() {
		colBg, colBgElevated, colBgSoft, colBgHover = bg, elevated, soft, hover
		colLine, colLineStrong = line, strong
		colText, colTextSoft, colTextMuted = text, secondary, muted
		colAccent, colAccentSoft, colAccentStr = accent, tint, highlight
		colDanger, colSuccess, colPrimaryTxt, colCard, shadowCard = danger, success, primary, card, shadow
	}
}
