package main

import (
	"context"
	"encoding/json"
	"github.com/ShakePeng/toolbox/sdk"
	"strings"
	"time"
)

// 旧版搜索配置只用于首次初始化。插件自行保存后以本地副本为准。
func (a *app) searchSeed(id string) []byte {
	var seed any
	switch id {
	case "vscode":
		seed = a.settings.LauncherVSCodeFolders
	case "trae":
		seed = a.settings.LauncherTraeFolders
	case "fork":
		seed = a.settings.LauncherForkFolders
	case "web-search":
		seed = a.settings.LauncherWebSearchEngines
	default:
		return nil
	}
	data, _ := json.Marshal(seed)
	return data
}
func (a *app) pluginAction(p *devPlugin, action string) {
	id := p.manifest.ID
	if !a.pluginEnabled(id) || a.storeBusy == id {
		return
	}
	if id == "translate" {
		if action == "settings" {
			a.sendTranslation(sdk.NewTraceID(), "", "settings")
		} else {
			a.translateClipboard()
		}
		return
	}
	if action == "quickAction" {
		switch id {
		case "screenshot":
			a.startCapture()
			return
		case "image-compress":
			a.showImageCompressor()
			return
		}
	}
	cmd := sdk.Command{Action: action, Light: a.settings.LightTheme}
	if p.manifest.Capabilities.Search {
		cmd.Data = a.searchSeed(id)
		if id == "web-search" {
			cmd.Args = a.webReservedWords()
		}
	}
	a.callPlugin(p, cmd)
}
func (s *launcherSession) searchPlugin() bool {
	key, q, ok := strings.Cut(strings.TrimLeft(s.query, " "), " ")
	if !ok || key == "" || s.win == nil {
		return false
	}
	a := s.app
	for _, cmd := range a.pluginCommands {
		id := strings.TrimPrefix(string(cmd.ID), "plugin-")
		p := a.plugins[id]
		if p == nil || !p.manifest.Capabilities.Search || !a.pluginEnabled(id) || a.storeBusy == id {
			continue
		}
		match := strings.EqualFold(key, a.pluginKeyword(id)) || strings.EqualFold(key, strings.ReplaceAll(p.manifest.Name, " ", ""))
		if !match && id == "web-search" {
			for _, alias := range a.searchAliases() {
				if strings.EqualFold(key, alias) {
					match = true
					q = alias + " " + q
					break
				}
			}
		}
		if !match {
			continue
		}
		s.results = nil
		s.selected = 0
		s.notice = ""
		s.fitHeight()
		seq := s.searchSeq
		valid := func() bool {
			return s.searchSeq == seq && a.plugins[id] == p && a.pluginEnabled(id) && a.storeBusy != id && !a.quitting
		}
		win := s.win
		time.AfterFunc(90*time.Millisecond, func() {
			win.Update(func() {
				if !valid() {
					return
				}
				request := sdk.Command{Action: "search", Args: []string{strings.TrimSpace(q)}, Light: a.settings.LightTheme, Data: a.searchSeed(id)}
				p.pending++
				p.calls++
				go func() {
					ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
					defer cancel()
					reply, err := p.process.Call(ctx, request)
					win.Update(func() {
						p.pending--
						if !valid() {
							return
						}
						if err != nil {
							s.notice = err.Error()
						} else {
							for _, row := range reply.Results {
								if row.ID == "" || row.Title == "" {
									continue
								}
								s.results = append(s.results, launcherItem{kind: launcherKindAction, title: row.Title, subtitle: row.Subtitle, path: id + "-" + row.ID, source: p, arg: row.ID})
								if len(s.results) >= launcherMaxResults {
									break
								}
							}
							if len(s.results) == 0 {
								s.notice = "没有匹配结果"
							}
						}
						s.fitHeight()
						s.refresh()
					})
				}()
			})
		})
		return true
	}
	return false
}
func (a *app) searchAliases() []string {
	if a.settings.WebAliases != nil {
		return a.settings.WebAliases
	}
	if len(a.settings.LauncherWebSearchEngines) == 0 {
		return nil
	}
	var keys []string
	for _, e := range a.settings.LauncherWebSearchEngines {
		keys = append(keys, e.Command)
	}
	return keys
}

func (a *app) webReservedWords() []string {
	words := []string{a.imageCompressCommand(), a.vscodeCommand(), a.traeCommand(), a.forkCommand()}
	for _, cmd := range append(builtinCommandTable(), a.pluginCommands...) {
		words = append(words, cmd.Names...)
	}
	return words
}
