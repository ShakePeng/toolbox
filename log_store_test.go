package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ShakePeng/toolbox-plugins/sdk"
	"toolbox/internal/plugin"
)

func TestPluginTraceProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过子进程集成测试")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.exe")
	if out, err := exec.Command("go", "build", "-o", path, "./internal/plugin/testdata/trace").CombinedOutput(); err != nil {
		t.Fatalf("构建测试插件失败：%v %s", err, out)
	}
	s := newLogStore(dir)
	defer s.close()
	old := log.Writer()
	log.SetOutput(s)
	defer log.SetOutput(old)
	p := plugin.Process{ID: "demo", Path: path, NewStderr: func() io.WriteCloser { return s.pluginWriter("demo") }}
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := p.Call(ctx, sdk.Command{Action: "open", TraceID: "trace-first", Args: []string{"私密样例"}}); err == nil {
		t.Fatal("缺少异常回复")
	}
	r, err := p.Call(ctx, sdk.Command{Action: "open"})
	if err != nil || !r.Visible {
		t.Fatal("异常后无法继续调用", err)
	}
	p.Close()
	s.close()
	host, err := os.ReadFile(filepath.Join(dir, "toolbox.log"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "plugins", "demo.log"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("私密样例")) || bytes.Contains(host, []byte("私密样例")) {
		t.Fatal("记录了异常原文")
	}
	var stack, success bool
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record struct{ TraceID, Msg, Stack string }
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if record.TraceID == "" || !strings.Contains(string(host), "traceId="+record.TraceID) {
			t.Fatal("宿主和插件调用标识不一致")
		}
		if record.Stack != "" && record.TraceID == "trace-first" {
			stack = true
		}
		if record.Msg == "业务处理完成" && record.TraceID != "trace-first" {
			success = true
		}
	}
	if !stack || !success {
		t.Fatal("未找到异常堆栈或下一次业务调用")
	}
}

func TestPluginLogStream(t *testing.T) {
	dir := t.TempDir()
	s := newLogStore(dir)
	w := s.pluginWriter("demo")
	for _, part := range []string{`{"pluginId":"fake","msg":"测`, `试","token":"隐私样例"}` + "\n旧插件 password=隐私样例\n", strings.Repeat("x", logLineLimit+1), "\n退出前"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	s.Write([]byte("宿主日志 token=隐私样例"))
	s.close()
	data, err := os.ReadFile(filepath.Join(dir, "plugins", "demo.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 || strings.Contains(string(data), "隐私样例") {
		t.Fatal("日志分行或脱敏失败")
	}
	for i, line := range lines {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) != nil || entry["pluginId"] != "demo" || !strings.Contains(entry["msg"].(string), []string{"测试", "旧插件", "已省略", "退出前"}[i]) {
			t.Fatal("插件日志格式错误", i)
		}
	}
	host, err := os.ReadFile(filepath.Join(dir, "toolbox.log"))
	if err != nil || !strings.Contains(string(host), "宿主日志") || strings.Contains(string(host), "隐私样例") {
		t.Fatal("宿主日志异常", err)
	}
}

func TestLogRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "toolbox.log")
	for _, v := range []string{"a", "b", "c", "d"} {
		if err := appendLog(path, strings.Repeat(v, logMaxBytes)); err != nil {
			t.Fatal(err)
		}
	}
	for suffix, want := range map[string]string{"": "d", ".1": "c", ".2": "b"} {
		data, err := os.ReadFile(path + suffix)
		if err != nil || len(data) != logMaxBytes || string(data[0]) != want {
			t.Fatal("轮转错误", suffix, err)
		}
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(path+".2", old, old); err != nil {
		t.Fatal(err)
	}
	s := newLogStore(dir)
	s.close()
	if _, err := os.Stat(path + ".2"); !os.IsNotExist(err) {
		t.Fatal("未清理过期日志")
	}
}
