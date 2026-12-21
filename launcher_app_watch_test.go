package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestApplicationDirectoryChanges(t *testing.T) {
	root := t.TempDir()
	group := filepath.Join(root, "Utilities")
	if err := os.Mkdir(group, 0700); err != nil {
		t.Fatal(err)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	roots := []string{root}
	watchAppDirs(w, roots)
	stop := make(chan struct{})
	done := make(chan struct{})
	changed := make(chan struct{}, 4)
	go func() { defer close(done); monitorAppEvents(w, roots, stop, func() { changed <- struct{}{} }) }()
	defer func() { close(stop); <-done }()
	wait := func() {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("未收到目录变化")
		}
	}
	app := filepath.Join(group, "Example.app")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(app, app+".tmp"); err != nil {
		t.Fatal(err)
	}
	wait()
	select {
	case <-changed:
		t.Fatal("连续变更应合并")
	case <-time.After(150 * time.Millisecond):
	}
	if err := os.Remove(app + ".tmp"); err != nil {
		t.Fatal(err)
	}
	wait()
}

func TestApplicationRefreshKeepsFileIndex(t *testing.T) {
	s, _, _ := newTestLauncherSession()
	files, gen := s.files, s.gen
	s.query = "code"
	s.rebuildResults()
	first, second := s.results[0].path, s.results[1].path
	s.selected = 1
	icon := &launcherIcon{}
	s.icons[first] = &launcherIcon{}
	s.icons[second] = icon
	original := s.apps
	for _, entry := range original {
		if entry.app.Path == second {
			s.applyApps([]launcherAppEntry{entry})
			break
		}
	}
	if len(s.results) != 1 || s.results[0].path != second || s.icons[first] != nil || s.icons[second] != icon {
		t.Fatal("卸载后结果或图标缓存错误")
	}
	s.applyApps(original)
	if len(s.results) != 2 || s.results[s.selected].path != second || s.query != "code" {
		t.Fatal("重新安装后未保留选中项和查询")
	}
	if s.files != files || s.gen != gen || !files.built {
		t.Fatal("应用刷新不应触发文件重建")
	}
}
