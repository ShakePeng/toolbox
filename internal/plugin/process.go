package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
)

// Process 由宿主按需启动。管道上的一次请求必须完整收到回复才能发送下一条。
type Process struct {
	RecycleIdle    bool
	idle           *time.Timer
	generation     uint64
	ID             string
	Path           string
	Development    bool
	NewStderr      func() io.WriteCloser
	DebugLog       bool
	TemporaryDebug func() bool
	running        atomic.Bool
	mu             sync.Mutex
	cmd            *exec.Cmd
	input          io.WriteCloser
	output         io.ReadCloser
	enc            *json.Encoder
	dec            *json.Decoder
	done           chan struct{}
}

func (p *Process) Running() bool { return p.running.Load() }

func (p *Process) start() error {
	if !filepath.IsAbs(p.Path) {
		return errors.New("插件入口必须是绝对路径")
	}
	cmd := exec.Command(p.Path)
	cmd.Dir = filepath.Dir(p.Path)
	cmd.Env = pluginEnv(p.Development)
	cmd.Stderr = os.Stderr
	if p.DebugLog || p.TemporaryDebug != nil && p.TemporaryDebug() {
		cmd.Env = append(cmd.Env, "TOOLBOX_LOG_LEVEL=debug")
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, writer, err := os.Pipe()
	if err != nil {
		in.Close()
		return err
	}
	cmd.Stdout = writer
	var stderr io.WriteCloser
	if p.NewStderr != nil {
		stderr = p.NewStderr()
		cmd.Stderr = stderr
		// 子进程可能继承日志管道，不能因此无限等待退出。
		cmd.WaitDelay = time.Second
	}
	err = cmd.Start()
	writer.Close()
	if err != nil {
		if stderr != nil {
			stderr.Close()
		}
		in.Close()
		out.Close()
		return err
	}
	done := make(chan struct{})
	p.cmd, p.input, p.output, p.done = cmd, in, out, done
	p.enc, p.dec = json.NewEncoder(in), json.NewDecoder(out)
	p.running.Store(true)
	go func() {
		err := cmd.Wait()
		if stderr != nil {
			stderr.Close()
		}
		if err != nil {
			log.Printf("插件 %s 退出：%v", filepath.Base(cmd.Path), err)
		}
		p.running.Store(false)
		close(done)
	}()
	return nil
}

// Call 在工作协程调用。超时后废弃整个会话，避免迟到的回复被下一次请求消费。
func (p *Process) Call(ctx context.Context, c sdk.Command) (reply sdk.Reply, err error) {
	if c.TraceID == "" {
		c.TraceID = sdk.NewTraceID()
	}
	return p.call(ctx, c, false)
}
func (p *Process) call(ctx context.Context, c sdk.Command, probe bool) (reply sdk.Reply, err error) {
	start := time.Now()
	verbose := p.TemporaryDebug != nil && p.TemporaryDebug()
	if verbose || c.Action != "status" {
		log.Printf("插件调用 pluginId=%s traceId=%s action=%s", p.ID, c.TraceID, c.Action)
	}
	defer func() {
		if !verbose && err == nil && c.Action == "status" {
			return
		}
		result := "ok"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			result = "timeout"
		case errors.Is(err, context.Canceled):
			result = "cancelled"
		case reply.Error != "":
			result = "plugin_error"
		case err != nil:
			result = "process_error"
		}
		log.Printf("插件返回 pluginId=%s traceId=%s action=%s result=%s durationMs=%d", p.ID, c.TraceID, c.Action, result, time.Since(start).Milliseconds())
	}()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return sdk.Reply{}, err
	}
	if p.cmd != nil {
		select {
		case <-p.done:
			p.close()
		default:
		}
	}
	if p.RecycleIdle {
		if p.idle != nil {
			p.idle.Stop()
		}
		p.generation++
		generation := p.generation
		defer func() {
			if p.cmd == nil {
				return
			}
			p.idle = time.AfterFunc(5*time.Minute, func() {
				p.mu.Lock()
				if p.generation != generation || p.cmd == nil {
					p.mu.Unlock()
					return
				}
				p.mu.Unlock()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				status, err := p.Call(ctx, sdk.Command{Action: "status"})
				p.mu.Lock()
				defer p.mu.Unlock()
				// 查询状态期间发生新调用时保留进程，避免关掉刚打开的设置窗口。
				if err == nil && !status.Visible && !status.Busy && p.generation == generation+1 {
					p.close()
				}
			})
		}()
	}
	ready := time.Now()
	first := p.cmd == nil
	if first && !probe && c.Action != "open" && c.Action != "settings" && c.Action != "quickAction" && c.Action != "search" && !(p.ID == "ai-supplier" && (c.Action == "suppliers" || c.Action == "translate")) {
		return sdk.Reply{}, nil
	}
	if first {
		if err := p.start(); err != nil {
			return sdk.Reply{}, fmt.Errorf("启动插件：%w", err)
		}
	}
	started := time.Now()
	result := make(chan error, 1)
	go func() {
		if first {
			var api int
			if err := p.dec.Decode(&api); err != nil {
				result <- err
				return
			}
			if api != sdk.APIVersion {
				result <- fmt.Errorf("不兼容的插件协议 %d", api)
				return
			}
		}
		if c.Action == "open" {
			var spawn, handshake time.Duration
			if first {
				spawn = started.Sub(ready)
				handshake = time.Since(started)
			}
			log.Printf("插件就绪 pluginId=%s traceId=%s action=open coldStart=%t waitMs=%d spawnMs=%d handshakeMs=%d", p.ID, c.TraceID, first, ready.Sub(start).Milliseconds(), spawn.Milliseconds(), handshake.Milliseconds())
		}
		if err := p.enc.Encode(c); err != nil {
			result <- err
			return
		}
		result <- p.dec.Decode(&reply)
	}()
	select {
	case err := <-result:
		if err != nil {
			p.close()
			return sdk.Reply{}, fmt.Errorf("插件通信：%w", err)
		}
		if reply.Error != "" {
			return reply, errors.New(reply.Error)
		}
		return reply, nil
	case <-ctx.Done():
		p.close()
		<-result
		return sdk.Reply{}, ctx.Err()
	}
}

func (p *Process) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.close()
}

func (p *Process) close() {
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	p.generation++
	if p.cmd == nil {
		return
	}
	p.input.Close()
	p.output.Close()
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Printf("停止插件：%v", err)
		}
		<-p.done
	}
	p.cmd = nil
}

// allowEnv 是插件进程保留的环境变量。宿主环境里可能有各种令牌和密钥，
// 插件是独立进程，不应继承这些内容。
var allowEnv = []string{"HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "PATH",
	"SystemRoot", "SYSTEMROOT", "windir", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "COMSPEC", "PATHEXT"}

// pluginEnv 生成插件进程的环境：只保留运行框架所需的基础变量，再写入运行模式。
func pluginEnv(development bool) []string {
	mode := "TOOLBOX_PLUGIN_MODE=store"
	if development {
		mode = "TOOLBOX_PLUGIN_MODE=dev"
	}
	return append(filterEnv(os.Environ()), mode)
}

func filterEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(allowEnv, name) {
			out = append(out, kv)
		}
	}
	return out
}
