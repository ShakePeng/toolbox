package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMainCloseSetting(t *testing.T) {
	a := newTestApp()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	a.section = "settings"
	tt := ui.NewTester(a.view, 900, 640)
	if a.settings.QuitOnMainClose {
		t.Fatal("默认应驻留托盘")
	}
	for _, label := range []string{"退出应用", "驻留托盘"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		cfg, err := loadConfig(a.configPath)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Settings.QuitOnMainClose != (label == "退出应用") {
			t.Fatalf("未保存 %s", label)
		}
	}
}

func TestLogPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "toolbox.log")
	if _, err := readLogTail(path); !os.IsNotExist(err) {
		t.Fatalf("缺失日志错误 %v", err)
	}
	for _, content := range []string{"", "第一行\n第二行\n", strings.Repeat("较早记录\n", 4000) + "最新记录\n"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		text, err := readLogTail(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(text) > logPreviewBytes || !strings.HasSuffix(strings.TrimSpace(content), text) || len(content) < logPreviewBytes && text != strings.TrimSpace(content) {
			t.Fatal("日志尾部读取错误")
		}
	}
	for _, light := range []bool{false, true} {
		a := newTestApp()
		a.settings.LightTheme = light
		a.section = "settings"
		a.logView = &logPreview{text: strings.Repeat("示例日志\n", 80) + "最新记录"}
		tt := ui.NewTester(a.view, 900, 640)
		a.logView.scroll.Y = math.MaxFloat32
		tt.Frame()
		if !tt.HasText("运行日志") || a.logView.scroll.MaxY <= 0 || a.logView.scroll.Y != a.logView.scroll.MaxY {
			t.Fatalf("日志未定位末尾 %v", a.logView.scroll)
		}
		if err := tt.Click("关闭日志"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.logView != nil {
			t.Fatal("日志窗口未关闭")
		}
	}
}
