package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestResolveProviderUsesAISupplier(t *testing.T) {
	a := newTestApp()
	p := Provider{Kind: "openai-compatible", SupplierID: "s", Model: "m", BaseURL: "legacy", Credentials: map[string]string{"apiKey": "fixture"}}
	if a.resolveProvider(p).Configured {
		t.Fatal("未安装供应商时不能使用 AI 翻译")
	}
	a.plugins = map[string]*devPlugin{aiSupplierID: {}}
	got := a.resolveProvider(p)
	if !got.Configured || got.BaseURL != "" || got.Credentials != nil {
		t.Fatal("不应向翻译插件传递供应商凭据")
	}
	a.settings.PluginEnabled = map[string]bool{aiSupplierID: false}
	if a.resolveProvider(p).Configured {
		t.Fatal("停用后不能使用 AI 翻译")
	}
}

// 打开 AI 翻译配置时自动选中第一个启用供应商和它的第一个模型。
func TestEnsureDraftSupplier(t *testing.T) {
	a := newTestApp()
	suppliers := []supplierInfo{{
		ID: "ai-1", Name: "A", Models: []string{"m1", "m2"},
	}}
	d := newDraft(2, a.providers[2])
	d.suppliers = suppliers
	a.ensureDraftSupplier(d)
	if d.SupplierID != "ai-1" || d.Model != "m1" {
		t.Fatalf("应默认选中第一个供应商和模型，实际 %+v", d)
	}

	// 已有合法选择时保持不变。
	d = &providerDraft{SupplierID: "ai-1", Model: "m2"}
	d.suppliers = suppliers
	a.ensureDraftSupplier(d)
	if d.Model != "m2" {
		t.Errorf("合法模型不应被改写，实际 %q", d.Model)
	}
}

func TestAITranslationModal(t *testing.T) {
	a := newTestApp()
	a.settings.TranslationEnabled = true
	a.section = "translation"
	suppliers := []supplierInfo{{
		ID: "ai-1", Name: "workbuddy",
		Models: []string{"m1", "m2"},
	}}
	a.plugins = map[string]*devPlugin{aiSupplierID: {}}
	a.openProvider(2)
	a.draft.suppliers = suppliers
	a.ensureDraftSupplier(a.draft)

	tt := ui.NewTester(a.view, 1080, 800)
	tt.Frame()
	for _, text := range []string{"AI 翻译", "供应商", "workbuddy", "模型"} {
		if !tt.HasText(text) {
			t.Errorf("弹窗应显示 %q，实际文本：%q", text, tt.Texts())
		}
	}
	if tt.HasText("API Key") || tt.HasText("Base URL") {
		t.Errorf("AI 翻译不应再手填地址和密钥，实际文本：%q", tt.Texts())
	}
}

func TestAITranslationModalWithoutSuppliers(t *testing.T) {
	a := newTestApp()
	a.settings.TranslationEnabled = true
	a.section = "translation"
	a.openProvider(2)

	tt := ui.NewTester(a.view, 1080, 800)
	tt.Frame()
	if !tt.HasText("前往插件商店") {
		t.Fatalf("没有供应商时应显示引导，实际文本：%q", tt.Texts())
	}
}

func TestAITranslationRequiresCompatiblePlugin(t *testing.T) {
	a := newTestApp()
	a.plugins[aiSupplierID] = &devPlugin{}
	a.openProvider(2)
	tt := ui.NewTester(a.view, 980, 720)
	if err := tt.Click("前往插件商店"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "store" || a.storePage.query != "划词翻译" || a.draft != nil {
		t.Fatal("旧翻译插件应引导更新")
	}
	a.plugins["translate"].manifest.Permissions = []string{"ai"}
	if a.aiUnavailable() != "" {
		t.Fatal("新版翻译插件应可使用供应商")
	}
}
