package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	hintHeadingHeight = 40
	hintRowHeight     = 40
	hintBottom        = 8
)

type launcherHint struct {
	id, title, value string
}

type launcherHints struct {
	triggers, shortcuts []launcherHint
	projects            []string
}

func (a *app) launcherHints() launcherHints {
	var h launcherHints
	if a.plugins["image-compress"] != nil && a.settings.ImageCompress.Enabled && a.imageCompressCommand() != "" {
		h.triggers = append(h.triggers, launcherHint{"image-compress", "图片压缩", a.imageCompressCommand()})
	}
	for _, cmd := range a.pluginCommands {
		if !cmd.enabled(a) {
			continue
		}
		kw := a.pluginKeyword(strings.TrimPrefix(string(cmd.ID), "plugin-"))
		if kw == "" {
			continue
		}
		if cmd.AcceptsText {
			kw += " "
		}
		h.triggers = append(h.triggers, launcherHint{string(cmd.ID), cmd.Title, kw})
	}
	for _, src := range a.projectSources() {
		if a.pluginKeyword(src.id) == "" {
			continue
		}
		h.triggers = append(h.triggers, launcherHint{src.id, src.label, src.prefix + " "})
		h.projects = append(h.projects, src.prefix)
	}
	if a.plugins["translate"] != nil && a.settings.TranslationEnabled && a.settings.Hotkeys.Translate != "" {
		h.shortcuts = append(h.shortcuts, launcherHint{"translate", "划词翻译", a.settings.Hotkeys.Translate})
	}
	if a.settings.ScreenshotEnabled && a.settings.Hotkeys.Screenshot != "" {
		h.shortcuts = append(h.shortcuts, launcherHint{"screenshot", "截图标注", a.settings.Hotkeys.Screenshot})
	}
	return h
}

func (h launcherHints) height() int {
	height := launcherHeaderHeight + launcherFooterHeight
	for _, items := range [][]launcherHint{h.triggers, h.shortcuts} {
		if len(items) > 0 {
			height += hintHeadingHeight + hintRowHeight*((len(items)+1)/2) + hintBottom
		}
	}
	return height
}

func (s *launcherSession) hints(c *ui.Context) {
	h := s.app.launcherHints()
	for i, items := range [][]launcherHint{h.triggers, h.shortcuts} {
		if len(items) == 0 {
			continue
		}
		triggers := i == 0
		ui.Column(c).Padding(0, 14, hintBottom, 14).Children(func() {
			heading := ui.Row(c).Height(hintHeadingHeight).AlignItems(ui.Center).Gap(12).Padding(0, 6)
			if !triggers {
				heading.BorderWidth(1, 0, 0, 0).BorderColor(colLine)
			}
			heading.Children(func() {
				if triggers {
					ui.Text(c, "触发词").FontSize(13).Bold().TextColor(colTextSoft)
					ui.Text(c, "在搜索框中输入").FontSize(12).TextColor(colTextMuted)
				} else {
					ui.Text(c, "常用快捷键").FontSize(13).Bold().TextColor(colTextSoft)
				}
			})
			for j := 0; j < len(items); j += 2 {
				ui.Row(c).Height(hintRowHeight).Gap(20).Children(func() {
					for _, item := range items[j:min(j+2, len(items))] {
						var cell ui.Element
						if triggers {
							cell = ui.Button(c.Key("trigger-"+item.id), "").Label("填入"+item.title+"触发词").Background(ui.Transparent).Border(0, ui.Transparent).Radius(8)
							cell.OnClick(func() {
								s.query = item.value
								s.inputSeq++
								s.selected = 0
								s.notice = ""
								s.rebuildResults()
								s.input.Focus(c)
							})
						} else {
							cell = ui.Row(c.Key("hint-" + item.id))
						}
						cell.Width((launcherWidth-28-20)/2).Height(hintRowHeight).Padding(0, 6).Children(func() {
							ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
								if id, ok := strings.CutPrefix(item.id, "plugin-"); ok && s.app.plugins[id] != nil {
									pluginIcon(c, s.app.plugins[id].icon, 24)
								} else {
									ui.Image(c, launcherToolIcons[item.id]).Size(24, 24)
								}
								ui.Text(c, item.title).FontSize(14).Bold()
								ui.Spacer(c)
								if triggers {
									ui.Row(c).Padding(3, 9).Radius(6).Background(colAccentSoft).MaxWidth(165).Children(func() {
										ui.Text(c, strings.TrimSpace(item.value)).Font("SF Mono, Menlo, monospace").FontSize(13).TextColor(colAccentStr).MaxLines(1)
									})
								} else {
									ui.Row(c).Gap(4).Children(func() {
										for _, part := range strings.Split(item.value, "+") {
											key := formatHotkey(part + "+")
											launcherKey(c, strings.TrimSuffix(key, "+"))
										}
									})
								}
							})
						})
					}
				})
			}
		})
	}
	ui.Row(c).Height(launcherFooterHeight).Padding(0, 18).AlignItems(ui.Center).Gap(8).Background(colBgElevated).BorderWidth(1, 0, 0, 0).BorderColor(colLine).Children(func() {
		tip := "点击触发词填入搜索框"
		if len(h.projects) > 0 {
			tip = "输入 " + strings.Join(h.projects, " 或 ") + " 后按空格搜索项目"
		}
		ui.Text(c, tip).Grow(1).MinWidth(0).MaxLines(1).FontSize(12).TextColor(colTextMuted)
		launcherKey(c, "Esc")
		ui.Text(c, "关闭").FontSize(12).TextColor(colTextMuted)
	})
}
