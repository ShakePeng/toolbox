package main

import (
	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectSession(t *testing.T) {
	a := newTestApp()
	a.plugins = nil
	a.section = "custom"
	a.storePage.ready = true
	a.storePage.ctx = t.Context()
	a.configPath = filepath.Join(t.TempDir(), "config.json")
	p := &debugProject{Dir: t.TempDir(), ID: "screenshot", Name: "截图标注", Official: true, cancel: func() {}}
	a.projects = map[string]*debugProject{p.key(): p}
	a.saveProjects()
	restored, e := readProjects(filepath.Dir(a.configPath))
	if e != nil || restored["screenshot"] == nil || restored["screenshot"].cancel != nil {
		t.Fatal("重启不应自动调试", e)
	}
	if !a.sectionVisible("store") || a.sectionVisible("local-store") {
		t.Fatal("侧栏入口异常")
	}
	tt := ui.NewTester(a.view, 900, 640)
	tt.Frame()
	if !tt.HasText("添加项目") || !tt.HasText("停止调试") {
		t.Fatal(tt.Texts())
	}
	m := sdk.Manifest{ID: "screenshot", Name: "截图标注", Entry: "example"}
	a.switchProject(p, 0, &m)
	if !a.plugins["screenshot"].process.Development {
		t.Fatal("未启用截图开发版")
	}
	a.projects["screenshot"].revision++
	a.switchProject(p, 0, nil)
	if !a.debugging("screenshot") {
		t.Fatal("过期结果未丢弃")
	}
	a.stopProject(p)
	if a.plugins["screenshot"] != nil || a.debugging("screenshot") {
		t.Fatal("停止后仍生效")
	}
}

func TestV18DebugMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":18,"settings":{"schemaVersion":18,"localDebug":true,"hotkeys":{"launcher":"Alt+F9"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadVersionedConfig(path, true)
	if err != nil || cfg.SchemaVersion != 19 || cfg.Settings.Hotkeys.Launcher != "Alt+F9" || len(cfg.Settings.PendingPlugins) > 0 {
		t.Fatal("升级失败", err)
	}
	if _, err = loadVersionedConfig(path, true); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "config.v18-*.bak"))
	if len(files) != 1 {
		t.Fatal("备份数量错误")
	}
}
