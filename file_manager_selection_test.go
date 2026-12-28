package main

import (
	"encoding/base64"

	"testing"
	"unicode/utf16"
)

// base64Decode 便于往返校验，与 powerShellEncodedCommand 的编码互逆。
func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// osascript 与 PowerShell 都是每行一个路径，行尾 \n 或 \r\n。
func TestParseFileManagerSelectionLines(t *testing.T) {
	if got := parseFileManagerSelectionLines(""); got != nil {
		t.Errorf("空输出应返回 nil，实际 %v", got)
	}
	if got := parseFileManagerSelectionLines("\r\n\n  \n"); got != nil {
		t.Errorf("全空白输出应返回 nil，实际 %v", got)
	}
	got := parseFileManagerSelectionLines("/tmp/a.png\r\n/Users/t/图片 2.jpg\n\n/tmp/b.webp\r\n")
	want := []string{"/tmp/a.png", "/Users/t/图片 2.jpg", "/tmp/b.webp"}
	if len(got) != len(want) {
		t.Fatalf("应解析出 %d 条路径，实际 %v", len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条应为 %q，实际 %q", i, want[i], got[i])
		}
	}
}

// -EncodedCommand 是 UTF-16LE 字节流的 base64，往返解码应与原文一致，
// 覆盖中文脚本文本（Windows 侧纯逻辑在 macOS 上也能测）。
func TestPowerShellEncodedCommand(t *testing.T) {
	script := "[Console]::OutputEncoding = UTF8\nWrite-Output 你好"
	enc := powerShellEncodedCommand(script)
	raw, err := base64Decode(enc)
	if err != nil {
		t.Fatalf("base64 解码失败：%v", err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("UTF-16LE 字节数应为偶数，实际 %d", len(raw))
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		// 小端：低字节在前。
		units[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	if got := string(utf16.Decode(units)); got != script {
		t.Errorf("解码往返不一致：%q", got)
	}
}
