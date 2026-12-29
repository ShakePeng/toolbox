package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"github.com/ShakePeng/toolbox-plugins/sdk"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
)

const (
	// v3Development 是编译期构建身份：开发构建使用独立的开发身份（应用名
	// Toolbox V3 Dev、不接入更新通道、不迁移 2.x 配置），正式发布构建为 false。
	v3Development = false

	appSubtitle = "轻巧的桌面工具箱"
	// releasePageURL 是 GitHub 发布页，“查看 Releases”和更新说明都指向它。
	releasePageURL = "https://github.com/ShakePeng/toolbox/releases"
)

// devMode 决定是否开启插件开发能力：dev-plugins 监听、本地插件页面，
// 以及默认不占用全局快捷键。开发构建始终开启；正式构建只在启动参数带
// --dev 或环境变量 TOOLBOX_DEV=1 时开启。只认启动参数，不写配置文件、
// 不提供界面开关，避免普通用户误开本地插件加载。
var devMode = v3Development || devRequested(os.Args[1:], os.Getenv)

// devRequested 判断启动参数是否要求开启插件开发模式。
func devRequested(args []string, getenv func(string) string) bool {
	if getenv("TOOLBOX_DEV") == "1" {
		return true
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--dev" {
			return true
		}
	}
	return false
}

// 正式升级沿用 2.x 的单实例锁和用户目录。开发版始终使用独立身份。
var appName = func() string {
	if v3Development {
		return "Toolbox V3 Dev"
	}
	return "Toolbox"
}()

//go:embed mygo.json
var mygoConfigJSON []byte

// appVersion 用打包后的版本号（Info.plist / exe 资源）；开发构建没有
// 包信息时从编译期嵌入的 mygo.json 读取，避免再手工同步一个版本常量。
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(mygoConfigJSON, &cfg); err == nil && cfg.Version != "" {
		return cfg.Version
	}
	return "dev"
}

// PermissionStatus 是宿主所需系统权限的快照。屏幕录制权限随截图插件走，
// 由插件进程自己申请和检测，宿主不再检查。
type PermissionStatus struct {
	Accessibility bool
}

// permissions 用 mygo 的权限检测读取真实状态，不再写死 false。
func permissions() PermissionStatus {
	return PermissionStatus{
		Accessibility: permissionflow.Allowed(permissionflow.Accessibility),
	}
}

// translationUnavailable 返回翻译不可用的原因，空字符串表示可用。
// translateClipboard 翻译剪贴板内容，供功能中心按钮使用。
// 必须在点击/回车这类事件路径上调用：读剪贴板要求应用已 ready。
func (a *app) translateClipboard() {
	traceID := sdk.NewTraceID()
	if reason := a.translationUnavailable(); reason != "" {
		a.translationNotice(traceID, reason, false)
		return
	}
	a.translateText(traceID, mygo.Clipboard.ReadText())
}

func (a *app) translationUnavailable() string {
	if a == nil || !a.settings.TranslationEnabled {
		return "划词翻译未开启，请先在功能中心打开"
	}
	if len(translationProviders(a.resolvedProviders())) == 0 {
		return "请先在功能中心配置并启用至少一个翻译服务"
	}
	return ""
}

// startTranslation 是全局快捷键与托盘入口：读取当前应用的选中文本再翻译。
func (a *app) startTranslation() {
	traceID := sdk.NewTraceID()
	if reason := a.translationUnavailable(); reason != "" {
		a.translationNotice(traceID, reason, false)
		return
	}
	// macOS 的选区读取依赖辅助功能；没有权限时直接提示，避免 AX 返回难懂的错误码。
	// Windows 走模拟 Ctrl+C，不需要授权。
	if runtime.GOOS == "darwin" && !permissionflow.Allowed(permissionflow.Accessibility) {
		a.translationNotice(traceID, "需要辅助功能权限才能读取选中文本，请到翻译设置中授权", true)
		return
	}
	start := time.Now()
	text, err := readSelectedText()
	if err != nil {
		// 这些失败都发生在浮窗打开之前，用浮窗提示，避免主窗口隐藏时毫无反馈。
		log.Printf("选区读取失败 pluginId=translate traceId=%s durationMs=%d", traceID, time.Since(start).Milliseconds())
		a.translationNotice(traceID, "读取选中文本失败："+err.Error(), true)
		return
	}
	log.Printf("选区读取完成 pluginId=translate traceId=%s bytes=%d durationMs=%d", traceID, len(text), time.Since(start).Milliseconds())
	a.translateText(traceID, text)
}

// translateText 是所有入口的统一出口：全局快捷键传入选区文本，功能中心的
// 「翻译剪贴板」按钮传入剪贴板内容。
func (a *app) translateText(traceID, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		// 没拿到文本不算失败：打开浮窗的编辑态，让用户直接输入。
		a.translationNotice(traceID, "没有可翻译的文字，直接在这里输入要翻译的内容", true)
		return
	}
	a.sendTranslation(traceID, text, "text")
}
func (a *app) translationNotice(traceID, msg string, allowEdit bool) {
	mode := "notice"
	if allowEdit {
		mode = "edit"
	}
	a.sendTranslation(traceID, msg, mode)
}

// onPermission 打开系统设置里的辅助功能授权页。
func (a *app) onPermission() {
	if err := permissionflow.OpenSettings(permissionflow.Accessibility); err != nil {
		a.toast("请手动打开 系统设置 → 隐私与安全性 完成授权")
	}
}

// trayIcon 画一个工具箱样式的托盘中图标。
// macOS 用纯黑模板图（由系统按明暗着色），其他平台用蓝色以便两种任务栏都可见。
func trayIcon() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	ink := color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	// 箱体
	draw.Draw(img, image.Rect(6, 12, 26, 26), image.NewUniform(ink), image.Point{}, draw.Src)
	// 提手
	draw.Draw(img, image.Rect(12, 7, 20, 10), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 9, 12, 13), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(20, 9, 22, 13), image.NewUniform(ink), image.Point{}, draw.Src)
	// 中间横条镂空
	draw.Draw(img, image.Rect(6, 18, 26, 20), image.NewUniform(color.NRGBA{}), image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
