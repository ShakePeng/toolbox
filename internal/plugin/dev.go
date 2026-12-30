package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/fsnotify/fsnotify"
)

func Project(dir string) (sdk.Manifest, error) {
	var m sdk.Manifest
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || actual != dir || !filepath.IsAbs(dir) {
		return m, errors.New("项目目录已变化，请重新选择")
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, fmt.Errorf("请选择包含 manifest.json 的插件目录：%w", err)
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return sdk.Manifest{}, err
	}
	if err = m.Validate(); err != nil {
		return sdk.Manifest{}, err
	}
	if m.Type == "" {
		if _, err = os.Stat(filepath.Join(dir, "go.mod")); err != nil {
			return sdk.Manifest{}, err
		}
	}
	m.Entry = ""
	return m, nil
}

func goTool() (string, error) {
	if path, err := exec.LookPath("go"); err == nil {
		return path, nil
	}
	for _, path := range []string{"/opt/homebrew/bin/go", "/usr/local/go/bin/go", "/usr/local/bin/go", `C:\Program Files\Go\bin\go.exe`} {
		if filepath.IsAbs(path) {
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
	}
	return "", errors.New("未找到 Go，请安装项目要求的 Go 工具链")
}

func buildProject(ctx context.Context, dir, out string, approved sdk.Manifest) (sdk.Manifest, error) {
	m, err := Project(dir)
	if err != nil {
		return m, err
	}
	if m.ID != approved.ID || m.Type != approved.Type || !slices.Equal(m.Permissions, approved.Permissions) {
		return m, errors.New("身份或权限变化，请停止调试并重新确认")
	}
	m.Entry = filepath.Join(out, fmt.Sprintf("%s-%d", m.ID, time.Now().UnixNano()))
	if m.Type != "" {
		return m, nil
	}
	goBin, err := goTool()
	if err != nil {
		return m, err
	}
	if runtime.GOOS == "windows" {
		m.Entry += ".exe"
	}
	args := []string{"build", "-buildvcs=false", "-o", m.Entry}
	if runtime.GOOS == "windows" {
		args = append(args, "-ldflags=-H=windowsgui")
	}
	cmd := exec.CommandContext(ctx, goBin, append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = append(filterEnv(os.Environ()), "GOWORK=auto", "GOFLAGS=")
	if data, err := cmd.CombinedOutput(); err != nil {
		return m, fmt.Errorf("构建失败：%w\n%s", err, data)
	}
	// 独立探测候选程序，失败时不影响正在工作的版本。
	probe := Process{ID: m.ID, Path: m.Entry, Development: true}
	defer probe.Close()
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = probe.call(timeout, sdk.Command{Action: "status"}, true)
	return m, err
}

func watchTree(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "build" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		return w.Add(path)
	})
}

// 每次保存使前一轮结果失效。只在构建完成后启动下一轮。
func Develop(ctx context.Context, dir string, approved sdk.Manifest, retry <-chan struct{}, publish func(string, *sdk.Manifest)) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	roots := []string{dir}
	if approved.Type == "" {
		if bin, e := goTool(); e == nil {
			cmd := exec.CommandContext(ctx, bin, "list", "-m", "-f", "{{if .Replace}}{{.Replace.Dir}}{{end}}", "github.com/ShakePeng/toolbox/sdk")
			cmd.Dir = dir
			cmd.Env = append(filterEnv(os.Environ()), "GOWORK=auto", "GOFLAGS=", "GOPROXY=off")
			if data, e := cmd.Output(); e == nil && strings.TrimSpace(string(data)) != "" {
				roots = append(roots, strings.TrimSpace(string(data)))
			}
		}
	}
	for _, root := range roots {
		if err = watchTree(w, root); err != nil {
			return err
		}
	}
	out, err := os.MkdirTemp("", "toolbox-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(out)
	type result struct {
		m   sdk.Manifest
		err error
	}
	built := make(chan result, 1)
	timer := time.NewTimer(0)
	defer timer.Stop()
	buildCtx, cancel := context.WithCancel(ctx)
	var running, dirty bool
	defer func() {
		cancel()
		if running {
			<-built
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			return err
		case <-retry:
			dirty = true
			timer.Reset(0)
		case event, ok := <-w.Events:
			if !ok {
				return nil
			}
			if event.Op == fsnotify.Chmod {
				continue
			}
			if slices.Contains(roots, event.Name) && (event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)) {
				return errors.New("项目或 SDK 目录已移动，请重新选择")
			}
			if event.Has(fsnotify.Create) {
				if info, e := os.Stat(event.Name); e == nil && info.IsDir() && !strings.HasPrefix(info.Name(), ".") && info.Name() != "build" && info.Name() != "node_modules" {
					if e = watchTree(w, event.Name); e != nil && !os.IsNotExist(e) {
						return e
					}
				}
			}
			dirty = true
			publish("等待编译", nil)
			timer.Reset(300 * time.Millisecond)
		case <-timer.C:
			if running {
				continue
			}
			dirty = false
			publish("编译中", nil)
			running = true
			go func() { m, e := buildProject(buildCtx, dir, out, approved); built <- result{m, e} }()
		case r := <-built:
			running = false
			if dirty || r.err != nil {
				if filepath.Dir(r.m.Entry) == out {
					os.Remove(r.m.Entry)
				}
				if dirty {
					timer.Reset(300 * time.Millisecond)
				} else {
					publish(r.err.Error(), nil)
				}
				continue
			}
			publish("等待切换", &r.m)
		}
	}
}
