package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPluginLogger(t *testing.T) {
	var out bytes.Buffer
	logger := newLogger(&out, false)
	logger.Debug("仅调试")
	logger.Info("完成", "textLength", 42, "apiKey", "隐私样例", "error", errors.New("请求失败 https://example.invalid/隐私样例"), "clipboard", "隐私样例")
	var data map[string]any
	if err := json.Unmarshal(out.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data["level"] != "INFO" || data["msg"] != "完成" || data["textLength"] != float64(42) || strings.Contains(out.String(), "隐私样例") {
		t.Fatal("日志字段、级别或脱敏错误")
	}
	out.Reset()
	newLogger(&out, true).Debug("调试信息")
	if !strings.Contains(out.String(), "DEBUG") {
		t.Fatal("未输出调试日志")
	}
}
