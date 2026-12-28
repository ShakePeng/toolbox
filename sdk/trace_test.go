package sdk

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandTrace(t *testing.T) {
	var logs, out bytes.Buffer
	old := logger
	logger = newLogger(&logs, true)
	defer func() { logger = old }()
	input := strings.NewReader(`{"Action":"open","traceId":"test-id","Args":["私密样例"]}
{"Action":"open"}
{"Action":"status"}`)
	err := Serve(input, &out, func(c Command) Reply {
		if c.TraceID == "" {
			t.Fatal("旧宿主命令缺少自动生成的标识")
		}
		if c.TraceID == "test-id" {
			panic("私密样例")
		}
		return Reply{Visible: true}
	})
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var version int
	var first, second Reply
	if dec.Decode(&version) != nil || version != APIVersion || dec.Decode(&first) != nil || first.Error == "" || dec.Decode(&second) != nil || !second.Visible {
		t.Fatal("异常后协议应继续工作")
	}
	for _, key := range []string{"test-id", "stack", "durationMs", "trace_test.go"} {
		if !strings.Contains(logs.String(), key) {
			t.Fatal("缺少日志字段", key)
		}
	}
	if strings.Contains(logs.String(), "status") || strings.Contains(logs.String()+out.String(), "私密样例") {
		t.Fatal("不应记录轮询、参数或异常原文")
	}
}
