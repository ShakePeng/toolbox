package sdk

import (
	"io"
	"log/slog"
	"os"
	"regexp"
)

var sensitiveField = regexp.MustCompile(`(?i)token|secret|password|passwd|authorization|cookie|api[-_]?key|clipboard|prompt|content|payload|base64|file[-_]?path|^((source|original|selected|translated)?text|key|path|data|body|args|headers|input|output|request|response)$`)
var sensitiveText = regexp.MustCompile(`(?i)(bearer\s+|[\w-]*(token|secret|password|passwd|authorization|cookie|api[-_]?key|clipboard|prompt|content|payload|filepath|text|path)\s*["']?\s*[:=：]|https?://|[a-z]:[\\/]|/(Users|home|tmp|var)/|sk-[a-z0-9])[\s\S]*`)

// RedactLog 同时用于 SDK 输出与宿主接收。自由文本命中敏感标记后舍弃余下内容。
func RedactLog(key, value string) string {
	if sensitiveField.MatchString(key) {
		return "[已隐藏]"
	}
	return sensitiveText.ReplaceAllString(value, "[已隐藏]")
}

func newLogger(out io.Writer, debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			for _, group := range groups {
				if sensitiveField.MatchString(group) {
					return slog.Attr{}
				}
			}
			if sensitiveField.MatchString(a.Key) {
				return slog.String(a.Key, "[已隐藏]")
			}
			switch a.Value.Kind() {
			case slog.KindString:
				return slog.String(a.Key, RedactLog("", a.Value.String()))
			case slog.KindAny:
				// 禁止无意间把完整配置、请求结构或带凭据的异常写入管道。
				switch v := a.Value.Any().(type) {
				case slog.Level:
					return a
				case error:
					return slog.String(a.Key, RedactLog("", v.Error()))
				default:
					return slog.Attr{}
				}
			}
			return a
		},
	}))
}

// stdout 专用于插件协议，开发模式才输出调试信息。
var logger = newLogger(os.Stderr, os.Getenv("TOOLBOX_PLUGIN_MODE") == "dev" || os.Getenv("TOOLBOX_LOG_LEVEL") == "debug")

func Debug(msg string, args ...any) { logger.Debug(msg, args...) }
func Info(msg string, args ...any)  { logger.Info(msg, args...) }
func Warn(msg string, args ...any)  { logger.Warn(msg, args...) }
func Error(msg string, args ...any) { logger.Error(msg, args...) }
