package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
	"toolbox/internal/store"
)

func TestCustomPage(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := newTestApp()
		a.settings.LightTheme = light
		a.storePage.ready = true
		tt := ui.NewTester(a.view, 900, 640)
		if err := tt.Click("插件开发"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("安装本地插件") || !tt.HasText("添加项目") {
			t.Fatal(tt.Texts())
		}
		snapshot := func(name string) {
			if os.Getenv("RENDER") == "" {
				return
			}
			f, e := os.Create(filepath.Join(os.TempDir(), "toolbox-custom-"+name+".png"))
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			if e = png.Encode(f, tt.Image()); e != nil {
				t.Fatal(e)
			}
		}
		snapshot("empty")
		if slices.Contains(tt.Texts(), "已安装插件") || slices.Contains(tt.Texts(), "开发指南") || !tt.HasText("使用 AI 开发插件") || !tt.HasText("手动开发插件") || tt.HasText("复制代码") {
			t.Fatal(tt.Texts())
		}
		for _, title := range []string{"AI 提示词", "手动开发指南"} {
			label := "查看" + title
			if title == "AI 提示词" {
				label = "查看 AI 提示词"
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if !tt.HasText(title) || title == "手动开发指南" && !tt.HasText("复制代码") {
				t.Fatal(tt.Texts())
			}
			snapshot(a.custom.guideDetail)
			if err := tt.Click("关闭" + title); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.custom.guideDetail != "" {
				t.Fatal("未关闭指南")
			}
		}
		if err := tt.Click("复制 AI 提示词"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.Clipboard() != pluginAIPrompt || a.toastMsg != "已复制 AI 提示词" {
			t.Fatal("未正确复制提示词", a.toastMsg)
		}
		tt.SetClipboard("保留原内容")
		tt.FailClipboard(io.ErrClosedPipe)
		if err := tt.Click("复制 AI 提示词"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.Clipboard() != "保留原内容" || a.toastMsg != "复制失败："+io.ErrClosedPipe.Error() {
			t.Fatal("复制失败未提示", a.toastMsg)
		}
		if err := tt.Click("插件商店"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("安装本地插件") || tt.HasText("添加项目") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("本地插件"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("暂无本地插件") {
			t.Fatal(tt.Texts())
		}
		var p store.Custom
		if err := json.Unmarshal([]byte(demoManifest("darwin-arm64")), &p.PackageManifest); err != nil {
			t.Fatal(err)
		}
		p.Dir = t.TempDir()
		p.Permissions = []string{"files"}
		a.custom.confirm = &customRequest{item: p, keyword: p.Keyword}
		tt.Frame()
		tt.Frame()
		snapshot("confirm")
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.custom.confirm != nil {
			t.Fatal("未关闭确认弹窗")
		}
		a.storePage.ctx = t.Context()
		a.custom.items = map[string]store.Custom{}
		for i := range 24 {
			sample := p
			sample.ID = fmt.Sprintf("demo-%d", i)
			sample.Keyword = sample.ID
			sample.Dir = t.TempDir()
			a.custom.items[sample.Key()] = sample
		}
		a.syncPlugins()
		tt.Frame()
		tt.Frame()
		if !tt.HasText(p.Name) {
			t.Fatal("安装列表空白")
		}
		snapshot("list")
		if err := tt.Click("详情" + p.Name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.details == nil || !a.details.local || a.details.loading || !tt.HasText("当前版本：v"+p.Version) {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("关闭详情"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		a.storePage.query = "demo-23"
		tt.Frame()
		if !tt.HasText(p.Name) || !tt.HasText("1") {
			t.Fatal("本地搜索未生效", tt.Texts())
		}
		a.storePage.query = "不存在的项目"
		tt.Frame()
		if !tt.HasText("没有匹配的插件") || a.storePage.filter != localFilter {
			t.Fatal("搜索后应保留本地分类", tt.Texts())
		}
		a.storePage.query = ""
		tt.Frame()
		if err := tt.Click("已安装"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(p.Name) || !tt.HasText("本地") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("卸载" + p.Name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.custom.confirm == nil || !a.custom.confirm.remove {
			t.Fatal("未打开卸载确认框")
		}
	}
}

// 使用指南中的源码构建真实程序，整个过程只读本地 SDK。
func TestCustomLifecycle(t *testing.T) {
	if storePlatform != "darwin-arm64" && storePlatform != "windows-amd64" {
		t.Skip("不支持的平台")
	}
	root := t.TempDir()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "main.go"), []byte(demoProgram), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(root, "demo"), filepath.Join(root, "main.go"))
	cmd.Dir = dir
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	var manifest sdk.PackageManifest
	if err = json.Unmarshal([]byte(demoManifest(storePlatform)), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.ID = "translate"
	m := store.Manager{Dir: filepath.Join(root, "custom"), Platform: storePlatform, Host: "3.0.0"}
	path := filepath.Join(root, "demo.zip")
	var old store.Custom
	for i, version := range []string{"1.0.0", "2.0.0", "2.0.0", "2.0.0", "1.0.0"} {
		manifest.Version = version
		f, e := os.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		z := zip.NewWriter(f)
		w, e := z.Create("manifest.json")
		if e != nil {
			t.Fatal(e)
		}
		if e = json.NewEncoder(w).Encode(manifest); e != nil {
			t.Fatal(e)
		}
		if runtime.GOOS == "darwin" {
			if _, e = z.Create("Demo.app/"); e != nil {
				t.Fatal(e)
			}
		}
		w, e = z.CreateHeader(&zip.FileHeader{Name: manifest.Entry, Method: zip.Store})
		if e != nil {
			t.Fatal(e)
		}
		src, e := os.Open(filepath.Join(root, "demo"))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = io.Copy(w, src); e != nil {
			t.Fatal(e)
		}
		src.Close()
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		f.Close()
		p, e := m.PrepareCustom(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(path); e != nil {
			t.Fatal(e)
		}
		// 在同版本重装时模拟写入失败，原安装记录仍须指向旧目录。
		if i == 2 {
			block := filepath.Join(filepath.Dir(old.Dir), "active.tmp")
			if e = os.Mkdir(block, 0700); e != nil {
				t.Fatal(e)
			}
			if _, e = m.CommitCustom(p, old); e == nil {
				t.Fatal("安装记录写入失败却报告成功")
			}
			if e = os.Remove(block); e != nil {
				t.Fatal(e)
			}
			items, e := m.LoadCustom()
			if e != nil || items[old.Key()].Dir != old.Dir {
				t.Fatal("重装失败破坏旧版本", items, e)
			}
			continue
		}
		next, e := m.CommitCustom(p, old)
		if e != nil {
			t.Fatal(e)
		}
		if old.Dir != "" {
			if _, e = os.Stat(old.Dir); !os.IsNotExist(e) {
				t.Fatal("残留旧版本")
			}
		}
		old = next
		items, e := m.LoadCustom()
		if e != nil || items["custom-translate"].Version != version {
			t.Fatal(items, e)
		}
	}
	a := newTestApp()
	a.storePage.ctx = t.Context()
	a.custom.items = map[string]store.Custom{old.Key(): old}
	a.syncPlugins()
	p := a.plugins[old.Key()]
	if p == nil || p.process.Running() || nativeTool(old.Key()) || !a.pluginEnabled(old.Key()) {
		t.Fatal("安装状态异常")
	}
	if c, _, ok := a.matchBuiltinCommand("demo"); !ok || c.ID != "plugin-custom-translate" {
		t.Fatal("未注册自定义命令")
	}
	a.settings.PluginEnabled = map[string]bool{old.Key(): false}
	if _, _, ok := a.matchBuiltinCommand("demo"); ok {
		t.Fatal("停用后仍能匹配")
	}
	delete(a.settings.PluginEnabled, old.Key())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err = p.process.Call(ctx, sdk.Command{Action: "open"}); err != nil {
		t.Fatal(err)
	}
	p.process.Close()
	if err = m.RemoveCustom(old); err != nil {
		t.Fatal(err)
	}
	delete(a.custom.items, old.Key())
	a.syncPlugins()
	if _, _, ok := a.matchBuiltinCommand("demo"); ok {
		t.Fatal("卸载后命令仍存在")
	}
	if items, e := m.LoadCustom(); e != nil || len(items) != 0 {
		t.Fatal(items, e)
	}
}

func TestCustomZipRejected(t *testing.T) {
	m := store.Manager{Dir: t.TempDir(), Platform: "darwin-arm64", Host: "3.0.0"}
	for _, name := range []string{"../escape", "/absolute", "dir\\escape", "Manifest.json", "demo.exe"} {
		path := filepath.Join(t.TempDir(), "bad.zip")
		f, e := os.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		z := zip.NewWriter(f)
		w, e := z.Create("manifest.json")
		if e != nil {
			t.Fatal(e)
		}
		io.WriteString(w, demoManifest("darwin-arm64"))
		w, e = z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		io.WriteString(w, "bad")
		z.Close()
		f.Close()
		if _, e = m.PrepareCustom(path); e == nil {
			t.Fatal("错误接受", name)
		}
		entries, e := os.ReadDir(m.Dir)
		if e != nil || len(entries) > 0 {
			t.Fatal("临时文件残留", entries, e)
		}
	}

}

// 可选检查由真实打包工具生成的 ZIP，验证过程不执行外部程序。
func TestCustomArchive(t *testing.T) {
	path := os.Getenv("TOOLBOX_TEST_CUSTOM_ZIP")
	if path == "" {
		t.Skip("未指定自定义 ZIP")
	}
	m := store.Manager{Dir: t.TempDir(), Host: "3.0.0", Platform: storePlatform}
	p, err := m.PrepareCustom(path)
	if err != nil {
		t.Fatal(err)
	}
	next, err := m.CommitCustom(p, store.Custom{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := m.LoadCustom()
	if err != nil || items[next.Key()].Dir != next.Dir {
		t.Fatal("包未正确恢复", err)
	}
}
