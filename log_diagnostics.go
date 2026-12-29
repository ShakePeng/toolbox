package main

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ShakePeng/toolbox-plugins/sdk"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s *logStore) debugging() bool { return time.Now().UnixNano() < s.debugUntil.Load() }

func (s *logStore) clearHistory() error {
	// 和写入、轮转互斥，避免删除确认后刚被换名的文件。
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	files, err := s.files()
	if err != nil {
		return err
	}
	for _, f := range files {
		if strings.HasSuffix(f.path, ".log") {
			continue
		}
		if err := os.Remove(f.path); err != nil {
			return err
		}
	}
	return nil
}

func (s *logStore) export(path, version string) error {
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return fmt.Errorf("请选择 .zip 文件")
	}
	files, err := s.files()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".toolbox-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	z := zip.NewWriter(f)
	summary, err := z.Create("system.txt")
	if err == nil {
		_, err = fmt.Fprintf(summary, "Toolbox %s\n%s/%s\n%s\n", version, runtime.GOOS, runtime.GOARCH, time.Now().Format(time.RFC3339))
	}
	for _, file := range files {
		if err != nil {
			break
		}
		name := file.info.Name()
		if filepath.Dir(file.path) != s.dir {
			name = "plugins/" + name
		}
		var dst io.Writer
		dst, err = z.Create(name)
		if err == nil {
			err = writeDiagnosticLog(dst, file)
		}
	}
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func writeDiagnosticLog(dst io.Writer, file managedLog) error {
	f, err := os.Open(file.path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(file.info, info) {
		return fmt.Errorf("日志已轮转，请重新导出")
	}
	scanner := bufio.NewScanner(io.LimitReader(f, file.info.Size()))
	for scanner.Scan() {
		line := scanner.Text()
		if filepath.Base(filepath.Dir(file.path)) == "plugins" {
			r := parseLogRecord("plugin", line)
			id, _, _ := strings.Cut(file.info.Name(), ".log")
			line = strings.TrimSuffix((logEntry{id, line, r.at}).format(), "\n")
		} else {
			line = sdk.RedactLog("", line)
		}
		if _, err := fmt.Fprintln(dst, line); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (a *app) logActions(c *ui.Context, v *logPreview) {
	s := a.logs
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if v.confirm {
			ui.Text(c, fmt.Sprintf("清理 %.2f MB 历史日志？保留当前文件。", float64(v.history)/(1<<20))).Grow(1)
			secondaryBtn(c, "取消").OnClick(func() { v.confirm = false })
			secondaryBtn(c, "确认清理", btnDanger).OnClick(func() { v.confirm = false; a.runDiagnostic(v, "") })
			return
		}
		label := "调试 15 分钟"
		if s.debugging() {
			label = "停止调试 · " + time.Unix(0, s.debugUntil.Load()).Format("15:04") + " 到期"
		}
		secondaryBtn(c, label).Tooltip("记录状态轮询，并为新启动的插件开启 DEBUG").OnClick(func() {
			if s.debugging() {
				s.debugUntil.Store(0)
				return
			}
			s.debugUntil.Store(time.Now().Add(15 * time.Minute).UnixNano())
			win := a.win
			time.AfterFunc(15*time.Minute, func() { win.Invalidate() })
		})
		secondaryBtn(c, "清理历史").Disabled(v.busy || v.history == 0).OnClick(func() { v.confirm = true })
		ui.Box(c).Grow(1)
		secondaryBtn(c, "打开日志目录").OnClick(func() {
			if err := mygo.Shell.OpenPath(s.dir); err != nil {
				v.notice = err.Error()
			}
		})
		primaryBtn(c, "导出诊断包").Disabled(v.busy).OnClick(func() {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出全部日志与系统摘要", Message: "日志已基础脱敏，分享前请检查内容。", DefaultPath: "Toolbox-" + time.Now().Format("20060102-150405") + ".zip", Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
			if err != nil {
				v.notice = err.Error()
				return
			}
			if path != "" {
				a.runDiagnostic(v, path)
			}
		})
	})
}

func (a *app) runDiagnostic(v *logPreview, path string) {
	v.busy = true
	v.notice = "正在处理…"
	win, s, version := a.win, a.logs, appVersion()
	go func() {
		var err error
		if path == "" {
			err = s.clearHistory()
		} else {
			err = s.export(path, version)
		}
		win.Update(func() {
			if a.quitting || a.logView != v {
				return
			}
			v.busy = false
			if err != nil {
				v.notice = "操作失败：" + err.Error()
				return
			}
			if path == "" {
				a.loadLogs(nil)
			} else {
				v.notice = "诊断包已导出，分享前请检查日志内容"
			}
		})
	}()
}
