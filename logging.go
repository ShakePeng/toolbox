package main

import (
	"bytes"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 单个日志文件的上限。超过后下一次启动时把旧文件改名为 .1，
// 只保留一份历史，避免长期运行时日志无限增长。
const logMaxBytes = 2 << 20

func logFilePath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "toolbox.log"), nil
}

func setupLogging() {
	path, err := logFilePath()
	if err != nil {
		log.Printf("定位日志文件失败：%v", err)
		return
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > logMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	// 文件放在前面：MultiWriter 遇到第一个写入错误就会停止，
	// Windows GUI 进程写 stderr 会失败，不能让它挡住文件写入。
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}

type logPreview struct {
	path, text string
	scroll     ui.ScrollState
}

// 日志只在启动时轮转，长时间运行后只读取尾部，避免整份日志参与排版。
const logPreviewBytes = 32 << 10

func readLogTail(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	start := max(0, info.Size()-logPreviewBytes)
	data, err := io.ReadAll(io.NewSectionReader(f, start, logPreviewBytes))
	if err != nil {
		return "", err
	}
	if start > 0 {
		if _, rest, ok := bytes.Cut(data, []byte("\n")); ok && len(rest) > 0 {
			data = rest
		}
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(data), "")), nil
}

func (a *app) openLog() {
	path, err := logFilePath()
	if err != nil {
		a.toast("无法定位日志文件：" + err.Error())
		return
	}
	view := &logPreview{path: path, text: "正在读取日志…"}
	a.logView = view
	win := a.win
	go func() {
		text, err := readLogTail(path)
		win.Update(func() {
			if a.quitting || a.logView != view {
				return
			}
			switch {
			case err != nil:
				view.text = "读取日志失败：" + err.Error()
			case text == "":
				view.text = "暂无日志记录"
			default:
				view.text = text
				view.scroll.Y = math.MaxFloat32
			}
		})
	}()
}

func (a *app) logModal(c *ui.Context) {
	view := a.logView
	if view == nil {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		_, h := c.Size()
		ui.Column(c).Width(720).Gap(16).Children(func() {
			if settingsHeader(c, "provider", "运行日志", "关闭日志") {
				open = false
			}
			ui.Scroll(c).Height(min(420, h-220)).TrackScroll(&view.scroll).Background(colBgSoft).Radius(8).Children(func() {
				ui.Text(c, view.text).WidthPercent(100).Padding(12).Font("SF Mono, Consolas, monospace").FontSize(12).Selectable()
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "最近 32 KB").Grow(1).FontSize(12).TextColor(colTextMuted)
				secondaryBtn(c, "打开日志文件").OnClick(func() {
					if err := mygo.Shell.OpenPath(view.path); err != nil {
						a.toast("打开日志文件失败：" + err.Error())
					}
				})
				primaryBtn(c, "刷新").OnClick(a.openLog)
			})
		})
	})
	if !open {
		a.logView = nil
	}
}
