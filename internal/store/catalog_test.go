package store

import (
	"os"
	"strings"
	"testing"
)

func TestCatalog(t *testing.T) {
	const entry = `{"id":"file-diff","name":"文件对比","keyword":"diff","apiVersion":1,"version":"0.1.0","assets":{"darwin-arm64":{"entry":"Demo","url":"https://example.org/demo.zip","size":123,"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}}}`
	data := `{"plugins":[` + entry + `]}`
	c, err := Read(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"文件", " DIFF ", "file-diff", ""} {
		if len(c.Search(q, "darwin-arm64")) != 1 {
			t.Fatal(q)
		}
	}
	if len(c.Search("", "windows-amd64")) != 0 {
		t.Fatal("平台过滤失败")
	}
	for _, bad := range []string{data + "{}", strings.Replace(data, "012345", "x", 1), strings.Replace(data, entry, entry+","+entry, 1), "{}"} {
		if _, err := Read(strings.NewReader(bad)); err == nil {
			t.Fatal("未拒绝损坏索引")
		}
	}
}

func TestLocalCandidate(t *testing.T) {
	path := os.Getenv("TOOLBOX_TEST_INDEX")
	if path == "" {
		t.Skip("未指定本地候选索引")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"darwin-arm64", "windows-amd64"} {
		if len(c.Search("file-diff", platform)) != 1 {
			t.Fatal(platform)
		}
	}
}
