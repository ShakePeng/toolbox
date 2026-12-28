package sdk

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func NewTraceID() string { return rand.Text() }

// Logger 只绑定调用标识和动作，异步任务可以保留它，不要保留命令中的凭据或正文。
func (c Command) Logger() *slog.Logger {
	return logger.With("traceId", c.TraceID, "action", c.Action)
}

// LogPanic 仅保留函数名和源码位置，不输出 panic 原值、参数或绝对路径。
func LogPanic(l *slog.Logger, stage string) {
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	var stack strings.Builder
	for {
		f, more := frames.Next()
		fmt.Fprintf(&stack, "%s (%s:%d)\n", f.Function, filepath.Base(f.File), f.Line)
		if !more {
			break
		}
	}
	l.Error("插件发生异常", "stage", stage, "stack", stack.String())
}

// Recover 也要在切换到 UI 线程后直接 defer，recover 无法跨协程生效。
func (c Command) Recover(reply *Reply) {
	if recover() != nil {
		*reply = Reply{Error: "插件执行异常，请查看插件日志"}
		LogPanic(c.Logger(), "command")
	}
}

func dispatch(c Command, handle func(Command) Reply) (reply Reply) {
	if c.TraceID == "" {
		c.TraceID = NewTraceID()
	}
	start := time.Now()
	defer func() {
		if reply.Error != "" {
			c.Logger().Error("命令失败", "durationMs", time.Since(start).Milliseconds())
		} else if c.Action != "status" {
			c.Logger().Info("命令完成", "durationMs", time.Since(start).Milliseconds())
		}
	}()
	defer c.Recover(&reply)
	if c.Action != "status" {
		c.Logger().Debug("收到命令")
	}
	return handle(c)
}
