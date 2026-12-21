package main

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

func applicationRoots() []string {
	switch runtime.GOOS {
	case "darwin":
		roots := []string{"/Applications", "/System/Applications", "/System/Library/CoreServices/Applications"}
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, "Applications"))
		}
		return roots
	case "windows":
		var roots []string
		for _, key := range []string{"APPDATA", "ProgramData"} {
			if base := os.Getenv(key); base != "" {
				roots = append(roots, filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs"))
			}
		}
		return roots
	}
	return nil
}

// fsnotify 不递归。macOS 与 MyGo 的枚举深度一致，Windows 覆盖开始菜单子目录。
func watchAppDirs(w *fsnotify.Watcher, roots []string) {
	watched := make(map[string]bool)
	for _, path := range w.WatchList() {
		watched[path] = true
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return nil
			}
			if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(path), ".app") {
				return filepath.SkipDir
			}
			if !watched[path] {
				if err := w.Add(path); err != nil {
					log.Printf("监听应用目录 %q 失败：%v", path, err)
				}
			}
			if runtime.GOOS == "darwin" && path != root {
				return filepath.SkipDir
			}
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			log.Printf("读取应用目录 %q 失败：%v", root, err)
		}
	}
}

func watchApplications(roots []string, stop <-chan struct{}, changed func()) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("创建应用监听失败：%v", err)
		return
	}
	defer w.Close()
	watchAppDirs(w, roots)
	monitorAppEvents(w, roots, stop, changed)
}

func monitorAppEvents(w *fsnotify.Watcher, roots []string, stop <-chan struct{}, changed func()) {
	var timer *time.Timer
	var tick <-chan time.Time
	for {
		select {
		case <-stop:
			if timer != nil {
				timer.Stop()
			}
			return
		case event, ok := <-w.Events:
			if !ok {
				return
			}
			if event.Op&(fsnotify.Create|fsnotify.Remove|fsnotify.Rename|fsnotify.Write) == 0 {
				continue
			}
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			log.Printf("应用目录监听异常：%v", err)
		case <-tick:
			tick = nil
			// 安装器可能同时创建新的应用分组目录。
			watchAppDirs(w, roots)
			changed()
			continue
		}
		if timer == nil {
			timer = time.NewTimer(time.Second)
		} else {
			timer.Reset(time.Second)
		}
		tick = timer.C
	}
}

func (s *launcherSession) stopAppWatch() {
	if s.appWatch != nil {
		close(s.appWatch)
		s.appWatch = nil
	}
}
