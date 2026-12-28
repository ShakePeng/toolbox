package plugin

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ShakePeng/toolbox-plugins/sdk"
)

func TestProcessRequiresAbsolutePath(t *testing.T) {
	p := Process{Path: "example"}
	if _, err := p.Call(t.Context(), sdk.Command{Action: "open"}); err == nil {
		t.Fatal("不应通过 PATH 查找插件")
	}
}

// 仅在显式提供示例程序时启动真实窗口，不影响无桌面的 CI。
func TestExampleWindow(t *testing.T) {
	path := os.Getenv("TOOLBOX_TEST_EXAMPLE")
	if path == "" {
		t.Skip("未指定示例插件")
	}
	p := Process{Path: path}
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	call := func(action string, light bool) sdk.Reply {
		t.Helper()
		r, err := p.Call(ctx, sdk.Command{Action: action, Light: light, Args: []string{"Toolbox", "插件联调"}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	start := time.Now()
	r := call("open", false)
	t.Logf("首次响应 %v", time.Since(start))
	cmd := p.cmd
	for !r.Focused && time.Since(start) < 5*time.Second {
		time.Sleep(50 * time.Millisecond)
		r = call("status", false)
	}
	if !r.Focused || r.Light {
		t.Fatalf("初始窗口状态 %+v", r)
	}
	if !call("theme", true).Light || !call("status", false).Light || cmd != p.cmd {
		t.Fatal("未复用窗口或主题未生效")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	call("open", true)
	if p.cmd == cmd {
		t.Fatal("进程异常退出后未重启")
	}
	next := p.cmd
	p.Close()
	if next.ProcessState == nil || !next.ProcessState.Success() {
		t.Fatal("插件未正常退出")
	}
}

func TestPluginEnvIsolated(t *testing.T) {
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "不应继承")
	t.Setenv("GITHUB_TOKEN", "不应继承")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "不应继承")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	for _, development := range []bool{false, true} {
		env := pluginEnv(development)
		want := "TOOLBOX_PLUGIN_MODE=store"
		if development {
			want = "TOOLBOX_PLUGIN_MODE=dev"
		}
		if !slices.Contains(env, want) {
			t.Fatalf("缺少运行模式：%v", env)
		}
		for _, kv := range env {
			name, value, _ := strings.Cut(kv, "=")
			if value == "不应继承" || name == "HTTP_PROXY" || name == "PATH" && value == "" {
				t.Fatalf("泄漏了宿主环境：%s", name)
			}
		}
		// Windows 的 SystemRoot 区分大小写不同，只断言基础变量被保留。
		if !slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "USERPROFILE=") }) {
			t.Fatalf("未保留基础变量：%v", env)
		}
	}
}
