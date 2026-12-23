package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadDiffFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := readDiffFile(dir); err == nil {
		t.Fatal("不能读取文件夹")
	}
	path := filepath.Join(dir, "示例.txt")
	for _, test := range []struct {
		input, want string
		invalid     bool
	}{
		{"\xef\xbb\xbf你好\r\n", "你好\r\n", false}, {"", "", false}, {"\xff", "", true}, {"a\x00b", "", true},
	} {
		if err := os.WriteFile(path, []byte(test.input), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := readDiffFile(path)
		if (err != nil) != test.invalid || !test.invalid && (file.Name != "示例.txt" || file.Text != test.want) {
			t.Errorf("读取 %q 得到 %+v，错误 %v", test.input, file, err)
		}
	}
	if err := os.Truncate(path, 5<<20+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readDiffFile(path); err == nil {
		t.Fatal("应拒绝超过 5 MB 的文件")
	}
}

func TestDiffFormatJSON(t *testing.T) {
	var service DiffWindow
	for _, sortKeys := range []bool{false, true} {
		text, err := service.FormatJSON(`{"z":9007199254740993,"a":1}`, sortKeys)
		if err != nil || !strings.Contains(text, "9007199254740993") || strings.HasPrefix(text, "{\n  \"a\"") != sortKeys {
			t.Fatalf("排序 %t，结果 %s，错误 %v", sortKeys, text, err)
		}
		if _, err := service.FormatJSON("{}{}", sortKeys); err == nil {
			t.Fatal("不应忽略尾部内容")
		}
	}
}
