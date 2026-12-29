package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func logFilePath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "toolbox.log"), nil
}

func setupLogging() *logStore {
	path, err := logFilePath()
	if err != nil {
		log.Printf("定位日志文件失败：%v", err)
		return nil
	}
	store := newLogStore(filepath.Dir(path))
	log.SetFlags(log.Flags() | log.Lmicroseconds)
	log.SetOutput(store)
	return store
}

type logPreview struct {
	logResult
	scroll                  ui.ScrollState
	keyword, notice, detail string
	level, source           string
	busy, confirm           bool
}

var logLevels = []string{"全部级别", "DEBUG", "INFO", "WARN", "ERROR"}

func (a *app) openLog() {
	if a.logs == nil {
		a.logView = nil
		return
	}
	a.logView = &logPreview{source: "全部来源", level: logLevels[0], logResult: logResult{sources: []string{"全部来源", "宿主"}}}
	a.loadLogs(nil)
}

func (a *app) loadLogs(record *logRecord) {
	v := a.logView
	q := logQuery{keyword: v.keyword}
	if v.level != logLevels[0] {
		q.level = v.level
	}
	if v.source != "全部来源" {
		q.source = v.source
	}
	if record != nil {
		q = logQuery{trace: record.trace}
	}
	v.busy = true
	v.notice = "正在读取日志…"
	win, store := a.win, a.logs
	go func() {
		result, err := store.query(q)
		win.Update(func() {
			if a.quitting || a.logView != v {
				return
			}
			v.busy = false
			v.notice = ""
			if err != nil {
				v.notice = "读取失败：" + err.Error()
				return
			}
			v.scroll = ui.ScrollState{}
			if record != nil {
				lines := []string{"调用链 · " + record.trace + fmt.Sprintf("  （%d / %d 条）", len(result.rows), result.count)}
				for i := len(result.rows) - 1; i >= 0; i-- {
					r := result.rows[i]
					if r.source == "" {
						lines = append(lines, "宿主  ·  "+r.raw)
					} else {
						var pretty bytes.Buffer
						if json.Indent(&pretty, []byte(r.raw), "", "  ") == nil {
							lines = append(lines, r.source+"  ·  "+r.level+"\n"+pretty.String())
						} else {
							lines = append(lines, r.raw)
						}
					}
				}
				v.detail = strings.Join(lines, "\n\n")
				if len(result.rows) == 0 {
					v.detail = record.raw
				}
				return
			}
			v.logResult = result
			if !slices.Contains(v.sources, v.source) {
				v.source = "全部来源"
			}
		})
	}()
}

func (a *app) logSection(c *ui.Context) {
	v := a.logView
	pad := a.contentPad(c)
	ui.Column(c.Key("section-logs")).Fill().Padding(28, pad).Gap(14).Children(func() {
		ui.Text(c, "运行日志").FontSize(22).Bold()
		if v == nil {
			ui.Text(c, "日志服务不可用").TextColor(colTextMuted)
			return
		}
		if v.detail != "" {
			secondaryBtn(c, "返回日志列表").OnClick(func() { v.detail = ""; v.scroll = ui.ScrollState{} })
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&v.scroll).Background(colCard).Border(1, colLine).Radius(12).Children(func() {
				ui.Text(c, v.detail).WidthPercent(100).Padding(12).FontSize(12).Selectable()
			})
			return
		}
		search := func() {
			if !v.busy {
				a.loadLogs(nil)
			}
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("log-search"), &v.keyword).Placeholder("搜索内容、插件或 TraceID").Label("搜索日志").Grow(1).MinWidth(0).Height(34).OnSubmit(search)
			ui.Select(c.Key("log-source"), &v.source, v.sources).Label("日志来源").Width(144).Height(34).Disabled(v.busy)
			ui.Select(c.Key("log-level"), &v.level, logLevels).Label("日志级别").Width(110).Height(34).Disabled(v.busy)
			primaryBtn(c, "查询").Disabled(v.busy).OnClick(search)
		})
		ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&v.scroll).Background(colCard).Border(1, colLine).Radius(12).Children(func() {
			if len(v.rows) == 0 && !v.busy {
				ui.Text(c, "暂无匹配日志").Padding(16).TextColor(colTextMuted)
			}
			for i, r := range v.rows {
				ui.Row(c.Key(fmt.Sprintf("log-%d", i))).Padding(10, 12).Gap(8).AlignItems(ui.Center).OnClick(func() {
					if v.busy {
						return
					}
					if r.trace == "" {
						v.detail = r.raw
						v.scroll = ui.ScrollState{}
						return
					}
					a.loadLogs(&r)
				}).Children(func() {
					stamp := "—"
					if !r.at.IsZero() {
						stamp = r.at.Local().Format("01-02 15:04:05")
					}
					source := r.source
					if source == "" {
						source = "宿主"
					}
					color := colTextMuted
					if r.level == "ERROR" {
						color = colDanger
					} else if r.level == "WARN" {
						color = colAccent
					}
					ui.Text(c, stamp).Width(104).FontSize(12).TextColor(colTextMuted)
					ui.Text(c, r.level).Width(50).FontSize(11).Bold().TextColor(color)
					ui.Text(c, source).Width(110).FontSize(12).MaxLines(1)
					ui.Text(c, r.message).Grow(1).MinWidth(0).FontSize(12).MaxLines(1)
					label := "详情"
					if r.trace != "" {
						label = "调用链"
					}
					ui.Text(c, label).Width(42).TextColor(colAccent).FontSize(12)
				})
			}
		})
		status := v.notice
		if status == "" {
			status = fmt.Sprintf("显示 %d / %d 条    ·    占用 %.2f / 100 MB    ·    保留 7 天", len(v.rows), v.count, float64(v.bytes)/(1<<20))
		}
		ui.Text(c, status).FontSize(12).TextColor(colTextMuted).MaxLines(1).Tooltip(status)
		a.logActions(c, v)
	})
}
