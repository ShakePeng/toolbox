package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogDiagnostics(t *testing.T) {
	s := &logStore{dir: t.TempDir()}
	for name, line := range map[string]string{
		"toolbox.log":        "2026/12/29 10:00:01 插件返回 traceId=abc result=timeout durationMs=1200",
		"plugins/demo.log.1": `{"time":"2026-12-29T10:00:00Z","level":"WARN","msg":"Retry","traceId":"abc","token":"private-example"}`,
		"plugins/demo.log":   `{"level":"INFO","traceId":"abcd"}`,
		"other.log.1":        "unrelated", "config.json": "unrelated",
	} {
		if err := appendLog(filepath.Join(s.dir, name), line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[logQuery]int{{trace: "abc"}: 2, {source: "宿主", level: "ERROR"}: 1, {keyword: "RETRY", level: "WARN", source: "demo"}: 1, {}: 3} {
		out, err := s.query(q)
		if err != nil || out.count != want || out.history == 0 {
			t.Fatalf("%v: %d %v", q, out.count, err)
		}
	}
	path := filepath.Join(s.dir, "diagnostic.zip")
	if err := s.export(path, "test"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 4 {
		t.Fatal("导出文件范围错误")
	}
	for _, file := range z.File {
		f, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || strings.Contains(string(b), "private-example") || strings.Contains(string(b), "unrelated") {
			t.Fatal("诊断包未脱敏", err)
		}
	}
	if err := s.clearHistory(); err != nil {
		t.Fatal(err)
	}
	out, err := s.query(logQuery{})
	if err != nil || out.history != 0 || out.count != 2 {
		t.Fatal("清理范围错误", err)
	}
	if _, err = os.Stat(filepath.Join(s.dir, "other.log.1")); err != nil {
		t.Fatal(err)
	}
}

func TestTemporaryDebug(t *testing.T) {
	s := newLogStore(t.TempDir())
	w := &pluginLogWriter{store: s, id: "demo", temporary: true}
	s.debugUntil.Store(time.Now().Add(time.Minute).UnixNano())
	w.Write([]byte("{\"level\":\"DEBUG\"}\n"))
	s.debugUntil.Store(time.Now().Add(-time.Second).UnixNano())
	w.Write([]byte("{\"level\":\"DEBUG\"}\n"))
	s.close()
	out, err := s.query(logQuery{level: "DEBUG"})
	if err != nil || out.count != 1 {
		t.Fatal("调试期限错误", err)
	}
}

func TestLogOrder(t *testing.T) {
	s := &logStore{dir: t.TempDir()}
	line := "2026/12/29 10:00:00.123456 插件调用 traceId=id\n2026/12/29 10:00:00.123456 插件返回 traceId=id\n"
	if err := appendLog(filepath.Join(s.dir, "toolbox.log"), line); err != nil {
		t.Fatal(err)
	}
	out, err := s.query(logQuery{trace: "id"})
	if err != nil || len(out.rows) != 2 || out.rows[0].message != "插件返回 traceId=id" || out.rows[0].at.Nanosecond() != 123456000 {
		t.Fatal("同秒日志顺序错误", err)
	}
}
