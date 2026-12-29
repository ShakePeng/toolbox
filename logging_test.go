package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	store := &logStore{dir: t.TempDir()}
	if err := appendLog(filepath.Join(store.dir, "toolbox.log"), strings.Repeat("较早记录\n", 4000)+"最新记录\n"); err != nil {
		t.Fatal(err)
	}
	result, err := store.query(logQuery{keyword: "最新"})
	if err != nil || result.count != 1 {
		t.Fatal("搜索最新日志失败", err)
	}
	for _, light := range []bool{false, true} {
		a := newTestApp()
		a.settings.LightTheme = light
		a.section = "logs"
		a.logs = store
		v := &logPreview{source: "全部来源", level: logLevels[0], logResult: logResult{sources: []string{"全部来源", "宿主", "image-compress"}}}
		for i := range 80 {
			r := logRecord{source: "image-compress", level: "INFO", message: "插件调用完成", trace: "demo", at: time.Now()}
			if i%2 == 0 {
				r.level = "ERROR"
				r.message = "插件请求失败"
			}
			v.rows = append(v.rows, r)
		}
		v.count = len(v.rows)
		a.logView = v
		tt := ui.NewTester(a.view, 900, 640)

		tt.Frame()
		if !tt.HasText("运行日志") || a.logView.scroll.MaxY <= 0 || a.logView.scroll.Y != 0 {
			t.Fatalf("日志未定位顶部 %v", a.logView.scroll)
		}
		if os.Getenv("RENDER") != "" {
			f, err := os.Create(filepath.Join(os.TempDir(), "toolbox-log-preview.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.logView != nil || a.section != "settings" || tt.HasText("查看日志") {
			t.Fatal("未正确切换至设置页")
		}
	}
}
