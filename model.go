package main

import (
	"runtime"
	"strings"
)

// 本文件对齐原项目（S-Tools）的 Rust 后端（src-tauri/src/models.rs）数据模型，
// 字段命名沿用 JSON 的 camelCase，方便日后直接迁移旧用户配置。

// configSchemaVersion 是落盘配置的版本。迁移必须按版本逐级判断，
// 不能只看“小于当前版本”，否则升级到 v3 会把 v2 用户的搜索源选择覆盖掉。
const configSchemaVersion = 18

// 云端批量同时压缩的张数：默认 3 张，实测 3 → 5 收益有限，再高容易撞 TinyPNG 限流。
const (
	defaultCloudConcurrency = 3
	minCloudConcurrency     = 1
	maxCloudConcurrency     = 6
)

// 云端额度刷新间隔（小时）：只在打开压缩窗口时检查，0 表示不自动刷新。
const (
	defaultQuotaRefreshHours = 6
	maxQuotaRefreshHours     = 720 // 30 天，足够填「一个月刷一次」又不会溢出
)

// HotkeySettings 是各插件绑定的全局快捷键（accelerator 字符串）。
type HotkeySettings struct {
	Translate  string `json:"translate"`
	Screenshot string `json:"screenshot"`
	// Launcher 默认留空：启动器不预设组合键，必须由用户手动录制。
	Launcher string `json:"launcher"`
}

// Settings 是应用级设置，对应原 AppSettings。
type Settings struct {
	LightTheme          bool           `json:"lightTheme"`
	QuitOnMainClose     bool           `json:"quitOnMainClose"`
	SchemaVersion       int            `json:"schemaVersion"`
	Hotkeys             HotkeySettings `json:"hotkeys"`
	TranslationEnabled  bool           `json:"translationEnabled"`
	ScreenshotEnabled   bool           `json:"screenshotEnabled"`
	LauncherSearchApps  bool           `json:"launcherSearchApps"`
	LauncherSearchFiles bool           `json:"launcherSearchFiles"`
	// LauncherVSCode 系列字段属于启动器的自定义命令。默认关闭，
	// 命令留空时按 code 处理，项目文件夹可以配置多个。
	LauncherVSCodeEnabled bool     `json:"launcherVSCodeEnabled"`
	LauncherVSCodeCommand string   `json:"launcherVSCodeCommand"`
	LauncherVSCodeFolders []string `json:"launcherVSCodeFolders"`
	// LauncherFork 是 Fork（Git 客户端）的同款配置，项目文件夹独立一份，
	// 只列出 Git 仓库。命令留空时按 fork 处理。
	LauncherForkEnabled bool     `json:"launcherForkEnabled"`
	LauncherForkCommand string   `json:"launcherForkCommand"`
	LauncherForkFolders []string `json:"launcherForkFolders"`
	// LauncherTrae 是 Trae（AI IDE）的同款配置，命令留空时按 trae 处理。
	LauncherTraeEnabled bool     `json:"launcherTraeEnabled"`
	LauncherTraeCommand string   `json:"launcherTraeCommand"`
	LauncherTraeFolders []string `json:"launcherTraeFolders"`
	// LauncherWebSearch 是启动器的网页搜索源。每个引擎配置触发词和含 %s
	// 的搜索地址，可以添加多个；默认关闭。
	LauncherWebSearchEnabled bool                   `json:"launcherWebSearchEnabled"`
	LauncherWebSearchEngines []LauncherSearchEngine `json:"launcherWebSearchEngines"`
	// AISuppliers 是独立于翻译插件的 AI 供应商配置，目前只做管理。
	// 每个供应商是 OpenAI 兼容服务，需要 Base URL、API Key 和模型列表。
	AISuppliers []AISupplier `json:"aiSuppliers"`
	// ImageCompress 保存图片压缩窗口的引擎、参数和 TinyPNG 凭据。
	ImageCompress ImageCompressSettings `json:"imageCompress"`
	TargetLang    string                `json:"targetLang"`
	// 只记录尚未恢复的旧版工具，用户之后主动卸载不会触发重装。
	PendingPlugins []string `json:"pendingPlugins,omitempty"`
	// PluginEnabled 记录没有专用设置字段的插件开关；false 为停用，缺省启用。
	PluginEnabled map[string]bool `json:"pluginEnabled,omitempty"`
	// PluginKeywords 覆盖插件清单里的启动器触发词；缺省使用清单 Keyword。
	PluginKeywords map[string]string `json:"pluginKeywords,omitempty"`
	// PluginHotkeys 覆盖插件清单里的全局快捷键；缺省使用清单 Hotkey。
	PluginHotkeys map[string]string `json:"pluginHotkeys,omitempty"`
	// LocalDebug 是开发模式的本地调试开关：开启后侧栏只显示本地插件入口，
	// 关闭后只显示插件商店；非开发模式忽略。
	LocalDebug             bool `json:"localDebug,omitempty"`
	LaunchAtLogin          bool `json:"launchAtLogin"`
	HasCompletedOnboarding bool `json:"hasCompletedOnboarding"`
}

// LauncherSearchEngine 是一个网页搜索源。URL 用 %s 表示查询词占位符。
type LauncherSearchEngine struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	URL     string `json:"url"`
}

// TinyPNGKey 记录一把云端 API Key 及当月已用次数。Key 与现有翻译凭据一样，
// 目前明文保存在本地配置中，任何日志和错误提示都只能使用脱敏后的内容。
type TinyPNGKey struct {
	Key string `json:"key"`
	// Usage 是当月已用次数，取服务端 Compression-Count 的最大值：
	// 压不动的图和 8 小时内重复上传的图服务端都不计费，本地按张数累加会多记；
	// 并发时计数会乱序返回，所以只认更大的那个，不能用最后一条覆盖。
	Usage int `json:"usage"`
	// UsageMonth 是 Usage 对应的月份（yyyy-mm）。跨月要清零，否则用量会一直累加下去；
	// 老配置没有这个字段，第一次更新时按当月处理，保留已有的 Usage。
	UsageMonth string `json:"usageMonth"`
}

// ImageCompressSettings 是图片压缩工具的持久化参数。
type ImageCompressSettings struct {
	Enabled     bool         `json:"enabled"`
	Engine      string       `json:"engine"` // local | tinypng
	JPEGQuality int          `json:"jpegQuality"`
	WebPQuality int          `json:"webpQuality"`
	MaxEdge     int          `json:"maxEdge"`
	TinyPNGKeys []TinyPNGKey `json:"tinyPngKeys"`
	// Command 是启动器里的唤起触发词，输入「触发词 + 空格」不再进项目模式，
	// 直接回车也开压缩窗口；与其他内置触发词（内置命令、VS Code 等）冲突时
	// 保存会回退默认值 tiny。
	Command string `json:"command"`
	// PNGLevel 是 0–6 的 PNG 优化级别：0 不优化、6 压缩率最高但最慢。
	PNGLevel int `json:"pngLevel"`
	// PNGLossy 控制 PNG 有损量化：颜色数超过 256 时量化到 256 色索引色。
	// 默认开启，因为无损编码对设计稿切图几乎压不动，量化才是本地压缩的主要收益。
	PNGLossy bool `json:"pngLossy"`
	// CloudConcurrency 是云端批量同时压缩的张数；零值（老配置）按默认值处理。
	CloudConcurrency int `json:"cloudConcurrency"`
	// QuotaRefreshHours 是云端额度的自动刷新间隔（小时）：只在打开压缩窗口时检查一次，
	// 距上次刷新超过这个间隔才重新取；0 表示不自动刷新（这里 0 是合法值，不能当默认值）。
	QuotaRefreshHours int `json:"quotaRefreshHours"`
	// QuotaRefreshedAt 是上一次成功刷新额度的 Unix 秒。要落盘，重启后仍然遵守间隔；
	// 失败不写，否则一次网络故障会把间隔白挡几个小时。
	QuotaRefreshedAt int64 `json:"quotaRefreshedAt"`
	// LegacyPNGOptimize 是旧版「PNG 使用最佳无损压缩」勾选框，只在 v12→v13 迁移时读取，
	// 迁移后置空，新配置里不再写这个字段。
	LegacyPNGOptimize *bool `json:"pngOptimize,omitempty"`
}

func defaultImageCompressSettings() ImageCompressSettings {
	return ImageCompressSettings{
		Engine: "local", Enabled: true, Command: "tiny", JPEGQuality: 80, WebPQuality: 80, PNGLevel: 3, PNGLossy: true,
		CloudConcurrency: defaultCloudConcurrency, QuotaRefreshHours: defaultQuotaRefreshHours,
	}
}

// AISupplier 是一个 OpenAI 兼容的 AI 供应商。API Key 和翻译凭据一样
// 目前明文保存在 config.json。
type AISupplier struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"baseUrl"`
	APIKey  string   `json:"apiKey"`
	Models  []string `json:"models"`
	Enabled bool     `json:"enabled"`
}

// Provider 是一个翻译服务配置，对应原 ProviderConfig / ProviderView。
// 凭据暂时写在本地 config.json（原版用系统钥匙串，后续阶段再迁移到 mygo.App 的 secrets）。
type Provider struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	Enabled        bool              `json:"enabled"`
	Configured     bool              `json:"configured"`
	Model          string            `json:"model"`
	BaseURL        string            `json:"baseUrl"`
	Description    string            `json:"description"`
	Credentials    map[string]string `json:"credentials"`
	UseSystemProxy bool              `json:"useSystemProxy"`
	// SupplierID 是 AI 翻译选择的 AI 供应商，地址和密钥在请求前从
	// AISuppliers 解析，不再冗余存在 Provider 里。
	SupplierID string `json:"supplierId"`
}

// Config 是落盘的完整配置，对应原 AppConfig。
type Config struct {
	SchemaVersion int        `json:"schemaVersion"`
	Settings      Settings   `json:"settings"`
	Providers     []Provider `json:"providers"`
}

// defaultOpenAIBaseURL 是内置 OpenAI 服务的默认地址。
// 用户只填 API Key 时也能直接用；自建/兼容服务可以改成自己的地址。
const defaultOpenAIBaseURL = "https://api.openai.com/v1"

// defaultHotkeys 按平台给出默认快捷键。
// Windows/Linux 上 F1 和 Alt+D 是系统/浏览器常用键，注册成全局快捷键会
// 抢走其他程序的输入，所以换成冲突更少的组合；macOS 保持原有默认值。
// 启动器是主入口，默认就绑定一个键（⌥Space / Ctrl+Alt+Space）。
func defaultHotkeys() HotkeySettings {
	// 同时运行正式版时不抢占全局按键，开发者仍可手动录制。
	if devMode {
		return HotkeySettings{}
	}
	if runtime.GOOS == "darwin" {
		return HotkeySettings{Translate: "Alt+D", Screenshot: "F1", Launcher: "Alt+Space"}
	}
	return HotkeySettings{Translate: "Ctrl+Alt+D", Screenshot: "Ctrl+Alt+S", Launcher: "Ctrl+Alt+Space"}
}

func defaultSettings() Settings {
	return Settings{
		SchemaVersion:      configSchemaVersion,
		Hotkeys:            defaultHotkeys(),
		TranslationEnabled: true,
		ScreenshotEnabled:  true,
		LauncherSearchApps: true,
		// 启动器成了主入口，文件搜索默认打开，否则浮窗看起来只是个应用启动器。
		LauncherSearchFiles:      true,
		LauncherVSCodeEnabled:    false,
		LauncherVSCodeCommand:    "code",
		LauncherVSCodeFolders:    nil,
		LauncherForkEnabled:      false,
		LauncherForkCommand:      "fork",
		LauncherForkFolders:      nil,
		LauncherTraeEnabled:      false,
		LauncherTraeCommand:      "trae",
		LauncherTraeFolders:      nil,
		LauncherWebSearchEnabled: false,
		LauncherWebSearchEngines: nil,
		ImageCompress:            defaultImageCompressSettings(),
		TargetLang:               "auto",
		LaunchAtLogin:            false,
		HasCompletedOnboarding:   false,
	}
}

func defaultProviders() []Provider {
	return []Provider{
		{
			ID:          "baidu",
			Name:        "百度翻译",
			Kind:        "baidu",
			Description: "百度翻译开放平台，适合中文语境。",
			Credentials: map[string]string{},
		},
		{
			ID:          "google",
			Name:        "Google 翻译",
			Kind:        "google",
			Description: "Google Cloud Translation，支持按需启用系统代理。",
			Credentials: map[string]string{},
		},
		{
			ID:          "openai",
			Name:        "AI 翻译",
			Kind:        "openai-compatible",
			Description: "选择 AI 供应商中已启用的模型进行翻译。",
			Credentials: map[string]string{},
		},
	}
}

func defaultConfig() Config {
	return Config{
		SchemaVersion: configSchemaVersion,
		Settings:      defaultSettings(),
		Providers:     defaultProviders(),
	}
}

// requiredCredentialKeys 返回某类服务判定“已配置”所需的凭据字段。
func requiredCredentialKeys(kind string) []string {
	switch kind {
	case "baidu":
		return []string{"appId", "secret"}
	case "google":
		return []string{"apiKey"}
	case "openai-compatible":
		return []string{"apiKey"}
	}
	return nil
}

// providerConfigured 判断凭据是否填写完整，等价于原版 configured 字段。
func providerConfigured(p Provider) bool {
	// AI 翻译的地址和密钥来自 AI 供应商，只需要选好供应商和模型。
	if p.Kind == "openai-compatible" {
		return strings.TrimSpace(p.SupplierID) != "" && strings.TrimSpace(p.Model) != ""
	}
	keys := requiredCredentialKeys(p.Kind)
	if len(keys) == 0 {
		return false
	}
	for _, k := range keys {
		if p.Credentials[k] == "" {
			return false
		}
	}
	return true
}

// targetLangOptions 是目标语言的显示名到语言代码的映射，顺序即下拉顺序。
var targetLangOptions = []struct {
	Label string
	Code  string
}{
	{"自动判断", "auto"},
	{"简体中文", "zh-CN"},
	{"繁体中文", "zh-TW"},
	{"英语", "en"},
	{"日语", "ja"},
	{"韩语", "ko"},
}

func langLabel(code string) string {
	for _, o := range targetLangOptions {
		if o.Code == code {
			return o.Label
		}
	}
	return targetLangOptions[0].Label
}

func langCode(label string) string {
	for _, o := range targetLangOptions {
		if o.Label == label {
			return o.Code
		}
	}
	return "auto"
}
