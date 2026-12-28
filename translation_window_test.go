//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 浮窗在有结果时渲染语言流向、原文、译文和错误提示。
func TestTranslationWindowRender(t *testing.T) {
	s := &translationSession{
		app:    newTestApp(),
		source: "hello world",
		pref:   "zh-CN",
		target: "zh-CN",
		results: []translationResult{
			{ProviderID: "baidu", Name: "百度翻译", Kind: "baidu", Text: "你好世界", Detected: "en", ElapsedMS: 168},
			{ProviderID: "google", Name: "Google 翻译", Kind: "google", Err: "请求超时，请重试"},
		},
	}
	tt := ui.NewTester(s.view, translationWidth, translationHeight)

	for _, want := range []string{"EN", "简中", "hello world", "百度翻译", "你好世界", "请求超时，请重试"} {
		if !tt.HasText(want) {
			t.Errorf("浮窗应显示 %q，实际文本：%q", want, tt.Texts())
		}
	}
}

// 单个服务加载中时，卡片内显示等待提示。
func TestTranslationWindowLoading(t *testing.T) {
	a := newTestApp()
	a.providers = []Provider{
		{ID: "baidu", Name: "百度翻译", Kind: "baidu", Enabled: true, Configured: true},
	}
	s := &translationSession{
		app:    a,
		source: "hello",
		target: "zh-CN",
		results: []translationResult{
			{ProviderID: "baidu", Name: "百度翻译", Kind: "baidu", Loading: true},
		},
	}
	tt := ui.NewTester(s.view, translationWidth, translationHeight)
	if !tt.HasText("翻译中…") {
		t.Errorf("加载中应显示等待提示，实际文本：%q", tt.Texts())
	}
}

// 浮窗打开前失败的提示也要能看见（主窗口隐藏时 toast 看不到）。
func TestTranslationWindowNotice(t *testing.T) {
	s := &translationSession{
		app:    newTestApp(),
		notice: "读取选中文本失败：没有检测到选中的文本",
	}
	tt := ui.NewTester(s.view, translationWidth, 210)
	if !tt.HasText("没有检测到选中的文本") {
		t.Errorf("浮窗应显示失败原因，实际文本：%q", tt.Texts())
	}
}

// 没有可用服务时给出配置引导，而不是空白窗口。
func TestTranslationWindowEmpty(t *testing.T) {
	s := &translationSession{
		app:    newTestApp(),
		source: "hello",
		target: "zh-CN",
	}
	tt := ui.NewTester(s.view, translationWidth, translationHeight)
	if !tt.HasText("还没有可用的翻译服务") {
		t.Errorf("空结果应显示配置提示，实际文本：%q", tt.Texts())
	}
}

// 极简版支持点击原文展开/收起、顶栏切换编辑态和缓存标记展示，且不展示模型名。
func TestTranslationWindowMinimalInteractions(t *testing.T) {
	s := &translationSession{
		app:    newTestApp(),
		source: "Graceful degradation keeps the UI usable when an external dependency fails.",
		pref:   "auto",
		target: "zh-CN",
		results: []translationResult{
			{ProviderID: "ai", Name: "AI 翻译", Kind: "openai-compatible", Model: "gpt-4o-mini", Text: "当外部依赖出现故障时，优雅降级能够让界面保持可用状态。", Detected: "en", Cached: true},
			{ProviderID: "ai2", Name: "AI 翻译 2", Kind: "openai-compatible", Model: "qwen-plus", Text: "外部依赖故障时，优雅降级保持界面可用。", Detected: "en", ElapsedMS: 320},
			{ProviderID: "baidu", Name: "百度翻译", Kind: "baidu", Text: "当外部依赖失败时，优雅降级可以使界面保持可用。", Detected: "en", ElapsedMS: 168},
		},
	}
	tt := ui.NewTester(s.view, translationWidth, 340)
	if !tt.HasText("缓存命中") || !tt.HasText("复制首选") {
		t.Fatalf("应显示缓存命中标签和复制首选按钮，实际文本：%q", tt.Texts())
	}
	if tt.HasText("gpt-4o-mini") || tt.HasText("qwen-plus") {
		t.Fatalf("翻译浮窗不应显示模型名，实际文本：%q", tt.Texts())
	}

	// 展开完整原文
	tt.Click("展开或收起原文")
	if !s.sourceExpanded {
		t.Errorf("点击原文条后应展开原文")
	}
	if !tt.HasText("收起") {
		t.Errorf("展开原文后应显示收起文案，实际文本：%q", tt.Texts())
	}

	// 切到编辑态再取消
	tt.Click("原文")
	if !s.editing {
		t.Errorf("点击原文按钮后应进入编辑态")
	}
	if !tt.HasText("重新翻译") {
		t.Errorf("编辑态应显示重新翻译按钮，实际文本：%q", tt.Texts())
	}
	tt.Click("取消")
	if s.editing {
		t.Errorf("点击取消后应退出编辑态")
	}

	// 打开目标语言下拉
	tt.Click("目标语言")
	if !s.targetMenu {
		t.Errorf("点击语言流向按钮后应展开下拉菜单")
	}
	if !tt.HasText("繁体中文") {
		t.Errorf("目标语言下拉应显示完整语言名，实际文本：%q", tt.Texts())
	}
}
