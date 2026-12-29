package store

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ShakePeng/toolbox-plugins/sdk"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadLifecycle(t *testing.T) {
	var body, idx []byte
	offline := false
	m := Manager{Dir: t.TempDir(), Host: "3.0.0", Platform: "darwin-arm64", Client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if offline {
			return nil, errors.New("离线")
		}
		b := body
		if r.URL.Host == "raw.githubusercontent.com" {
			b = idx
		}
		return &http.Response{StatusCode: 200, Request: r, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})}}
	build := func(version, path string) Plugin {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		f, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(version)); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		body = buf.Bytes()
		asset := Asset{Entry: "bin/demo", URL: "https://github.com/ShakePeng/toolbox-plugins/releases/download/demo/v" + version + "/demo.zip", Size: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}
		p := Plugin{Manifest: sdk.Manifest{ID: "demo", Name: "示例", Keyword: "demo", APIVersion: 1}, Version: version, MinHost: "3.0.0", Assets: map[string]Asset{m.Platform: asset}}
		idx, _ = json.Marshal(Catalog{Plugins: []Plugin{p}})
		return p
	}
	ctx := t.Context()
	v1 := build("1.0.0", "bin/demo")
	if _, err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := m.Install(ctx, v1, State{})
	if err != nil {
		t.Fatal(err)
	}
	old := m.Manifest(v1).Entry
	fail := func(p Plugin) {
		t.Helper()
		if _, err = m.Install(ctx, p, state); err == nil {
			t.Fatal("应拒绝更新")
		}
		if data, err := os.ReadFile(old); err != nil || string(data) != "1.0.0" {
			t.Fatal("旧版本已损坏")
		}
	}
	fail(v1)
	fail(build("1.1.0", "../escape"))
	v2 := build("1.2.0", "bin/demo")
	bad := v2
	bad.Keyword = "changed"
	fail(bad)
	bad = v2
	bad.MinHost = "4.0.0"
	fail(bad)
	body[0] ^= 1
	fail(v2)
	body[0] ^= 1
	offline = true
	fail(v2)
	if _, err = m.Refresh(ctx); err == nil {
		t.Fatal("预期离线")
	}
	if cache, err := os.ReadFile(filepath.Join(m.Dir, "index.json")); err != nil || !strings.Contains(string(cache), "1.0.0") {
		t.Fatal("缓存丢失")
	}
	// 模拟无网络时从随升级包提供的离线产物恢复，同时保留原有在线升级覆盖。
	cached := m
	cached.Dir = t.TempDir()
	packages := filepath.Join(cached.Dir, "packages")
	if err = os.Mkdir(packages, 0700); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(packages, v2.Assets[m.Platform].SHA256+".zip")
	if err = os.WriteFile(zipPath, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = cached.Install(ctx, v2, State{}); err == nil {
		t.Fatal("损坏的离线包不应安装")
	}
	if err = os.WriteFile(zipPath, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(cached.path(v2), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cached.path(v2), "old"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = cached.Install(ctx, v2, State{}); err != nil {
		t.Fatal("离线恢复失败", err)
	}
	if _, err = cached.Install(ctx, v2, State{}); err == nil {
		t.Fatal("不能覆盖有效记录")
	}
	leftovers, e := filepath.Glob(filepath.Join(cached.Dir, "installed", "demo", ".interrupted-*", "1.2.0", "old"))
	if e != nil || len(leftovers) != 1 {
		t.Fatal("中断的安装目录未保留")
	}
	offline = false
	state, err = m.Install(ctx, v2, state)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := m.Load()
	if err != nil || loaded["demo"].Current.Version != "1.2.0" || state.Previous.Version != "1.0.0" {
		t.Fatal("恢复版本失败", err)
	}
	if _, err = os.Stat(old); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(m.Dir, "config.json")
	if err = os.WriteFile(data, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = m.Remove(v2); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(data); err != nil {
		t.Fatal("卸载影响配置")
	}
	if _, err = os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("未卸载旧版本")
	}
}

func TestExtendedPermissionCatalog(t *testing.T) {
	index := `{"plugins":[],"extendedPlugins":[{"id":"demo","name":"录音","keyword":"record","version":"1.0.0","apiVersion":1,"permissions":["microphone"],"assets":{"darwin-arm64":{"entry":"demo","url":"demo.zip","size":1,"sha256":"` + strings.Repeat("0", 64) + `"}}}]}`
	catalog, err := Read(strings.NewReader(index))
	if err != nil || len(catalog.Plugins) != 1 || catalog.Plugins[0].ID != "demo" {
		t.Fatal("扩展权限插件未加载", err)
	}
	if _, err := Read(strings.NewReader(strings.Replace(index, "microphone", "unknownPermission", 1))); err == nil {
		t.Fatal("扩展列表也必须校验权限")
	}
}
