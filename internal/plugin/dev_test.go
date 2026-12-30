package plugin

import (
	"context"
	"github.com/ShakePeng/toolbox/sdk"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectReload(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	path := filepath.Join(dir, "manifest.json")
	write := func(label string) {
		if err := os.WriteFile(path, []byte(`{"id":"trae","name":"Trae","keyword":"trae","apiVersion":1,"type":"project","label":"`+label+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("A")
	m, err := Project(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan string, 2)
	go func() {
		if e := Develop(ctx, dir, m, nil, func(_ string, x *sdk.Manifest) {
			if x != nil {
				ready <- x.Label
			}
		}); e != nil {
			ready <- e.Error()
		}
	}()
	for _, want := range []string{"A", "B"} {
		if want == "B" {
			write("B")
		}
		select {
		case got := <-ready:
			if got != want {
				t.Fatal(got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("监听超时")
		}
	}
}

func TestBuildScreenshot(t *testing.T) {
	if os.Getenv("TOOLBOX_TEST_SCREENSHOT_BUILD") != "1" {
		t.Skip("需要本机插件源码及桌面环境")
	}
	dir, err := filepath.Abs("../../../toolbox-plugins/plugins/screenshot")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Project(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = buildProject(t.Context(), dir, t.TempDir(), m); err != nil {
		t.Fatal(err)
	}
}
func TestProjectApproval(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"id":"trae","name":"Trae","keyword":"trae","apiVersion":1,"type":"project","label":"Trae"}`), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Project(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.ID = "vscode"
	if _, err = buildProject(t.Context(), dir, t.TempDir(), m); err == nil {
		t.Fatal("身份变化不能自动构建")
	}
}

func TestNativeReloadRecovery(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("manifest.json", `{"id":"demo","name":"示例","keyword":"demo","apiVersion":1}`)
	write("go.mod", "module example.com/demo\n\ngo 1.23\n")
	const source = `package main
import ("fmt";"bufio";"os")
func main(){fmt.Println(1);s:=bufio.NewScanner(os.Stdin);for s.Scan(){fmt.Println("{}")}}`
	write("main.go", source)
	m, err := Project(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	results := make(chan string, 16)
	done := make(chan error, 1)
	go func() {
		done <- Develop(ctx, dir, m, nil, func(status string, m *sdk.Manifest) {
			if m != nil {
				results <- m.Entry
			} else if status != "等待编译" && status != "编译中" {
				results <- status
			}
		})
	}()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	read := func() string {
		select {
		case v := <-results:
			return v
		case <-time.After(60 * time.Second):
			t.Fatal("项目构建超时")
		}
		return ""
	}
	first := read()
	if !filepath.IsAbs(first) {
		t.Fatal(first)
	}
	write("main.go", "package main\nfunc")
	if failure := read(); !strings.Contains(failure, "构建失败") {
		t.Fatal(failure)
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatal("旧版本应保留", err)
	}
	write("main.go", source+"\n")
	write("main.go", source+"\n\n")
	if next := read(); next == first || !filepath.IsAbs(next) {
		t.Fatal(next)
	}
}
