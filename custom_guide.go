package main

import (
	"runtime"
	"strings"

	"github.com/ShakePeng/toolbox/sdk"
	"github.com/egoist/mygo/ui"
)

const demoProgram = `package main

import (
    "log"
    "os"

    "github.com/ShakePeng/toolbox/sdk"
)

func main() {
    err := sdk.Serve(os.Stdin, os.Stdout, func(c sdk.Command) sdk.Reply {
        if c.Action == "open" {
            c.Logger().Info("示例插件已运行")
        }
        return sdk.Reply{}
    })
    if err != nil {
        log.Fatal(err)
    }
}`

const guideSDKVersion = "v0.2.0"
const sdkInstall = "go get github.com/ShakePeng/toolbox/sdk@" + guideSDKVersion
const demoSetup = "go mod init demo\n" + sdkInstall

const pluginAIPrompt = `请帮我开发一个 Toolbox 自定义插件，目标平台为 ` + storePlatform + `。

请在插件项目目录工作。若尚无 go.mod，请先在独立目录执行 go mod init demo。保留已有项目设置，安装 SDK：
` + sdkInstall + `

执行以下命令定位 SDK：
go list -m -f '{{.Dir}}' github.com/ShakePeng/toolbox/sdk

先读取输出目录中的 AGENTS.md 和 README.md，按其中的通信协议、权限声明、清单和打包规范实现。不要修改 SDK 缓存。若找不到该文件，请先检查实际模块版本和本地 replace。
面向 Toolbox 3.2，apiVersion 保持 1。按需在 capabilities 中声明 settings、quickAction、acceptsText 或 search，使用新能力时设置 minHostVersion 为 3.2.0。只声明实际实现的入口，不强制提供启动按钮。业务设置和窗口由插件管理，启停、快捷键、触发词、构建和热重载由宿主管理。
独立设置窗口要复用并通过 status 如实报告 Visible 和 Busy。搜索插件处理 search 和 execute，执行前校验结果 ID。
完成后测试已声明的入口，并生成适用于目标平台的独立 ZIP，告知我文件路径、触发词、权限和实际验证结果。

我的插件需求：
【请在这里描述功能、输入和期望的结果】`

const demoMacBuild = `mkdir -p Demo.app/Contents/MacOS
go build -o Demo.app/Contents/MacOS/Demo .
zip -r demo.zip manifest.json Demo.app`
const demoWindowsBuild = `go build -ldflags="-H windowsgui" -o demo.exe .
Compress-Archive -Path manifest.json,demo.exe -DestinationPath demo.zip -Force`

func demoManifest(platform string) string {
	entry := "Demo.app/Contents/MacOS/Demo"
	if platform == "windows-amd64" {
		entry = "demo.exe"
	}
	return `{
  "id": "demo",
  "name": "插件示例",
  "author": "示例作者",
  "description": "在运行日志中写入一条消息",
  "keyword": "demo",
  "category": "other",
  "apiVersion": 1,
  "version": "1.0.0",
  "platform": "` + platform + `",
  "entry": "` + entry + `",
  "permissions": []
}`
}

func (a *app) customGuide(c *ui.Context) {
	for _, guide := range []struct{ id, title, body string }{
		{"ai", "使用 AI 开发插件", "将提示词发给 AI 编程助手，补充需求后让它按 SDK 指南开发并打包。"},
		{"manual", "手动开发插件", "从创建 Go 模块到导入 ZIP，按步骤编写插件、配置权限并调试。"},
	} {
		ui.Row(c.Key(guide.id)).AlignItems(ui.Center).Gap(16).Padding(16).Background(colCard).Radius(16).Border(1, colLine).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				ui.Text(c, guide.title).FontSize(16).Bold()
				ui.Text(c, guide.body).FontSize(13).TextColor(colTextSoft)
			})
			ui.Row(c).Gap(8).Children(func() {
				label := "查看手动开发指南"
				if guide.id == "ai" {
					label = "查看 AI 提示词"
				}
				if secondaryBtn(c, "查看").Label(label).Clicked() {
					a.custom.guideDetail = guide.id
				}
				if guide.id == "ai" {
					a.copyPromptButton(c)
				}
			})
		})
	}
}

func (a *app) copyPromptButton(c *ui.Context) {
	if primaryBtn(c.Key("copy-plugin-ai"), "复制 AI 提示词").Clicked() {
		c.WriteClipboardThen(pluginAIPrompt, func(err error) {
			if err != nil {
				a.toast("复制失败：" + err.Error())
				return
			}
			a.toast("已复制 AI 提示词")
		})
	}
}

func (a *app) guideModal(c *ui.Context) {
	open := true
	ai := a.custom.guideDetail == "ai"
	title := "手动开发指南"
	if ai {
		title = "AI 提示词"
	}
	w, h := c.Size()
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(min(640, w-96)).Gap(16).Children(func() {
			ui.Text(c, title).FontSize(18).Bold()
			ui.Scroll(c.Key("guide-" + a.custom.guideDetail)).MaxHeight(h - 192).Children(func() {
				ui.Column(c).Gap(16).Children(func() {
					if ai {
						for paragraph := range strings.SplitSeq(pluginAIPrompt, "\n\n") {
							ui.Text(c, paragraph).FontSize(14)
						}
					} else {
						manualGuide(c)
					}
				})
			})
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				if secondaryBtn(c, "关闭").Label("关闭" + title).Clicked() {
					open = false
				}
				if ai {
					a.copyPromptButton(c)
				}
			})
		})
	})
	if !open {
		a.custom.guideDetail = ""
	}
}

func manualGuide(c *ui.Context) {
	build := demoMacBuild
	if runtime.GOOS == "windows" {
		build = demoWindowsBuild
	}
	steps := []struct{ title, body, code string }{
		{"01   创建 Go 模块", "安装 Go 1.27.3 或更高版本，在空目录运行以下命令。示例使用 SDK " + guideSDKVersion + "。", demoSetup},
		{"02   编写 main.go", "sdk.Serve 负责握手和读取命令。open 时执行功能，c.Args 接收参数。stdout 只用于协议，日志使用 c.Logger()。处理 status 时通过 sdk.Reply 的 Busy 和 Visible 报告任务与窗口状态。", demoProgram},
		{"03   保存 manifest.json", "清单位于 ZIP 根目录。id 以小写字母开头，仅含小写字母、数字与连字符，最多 64 个字符。宿主自动加 custom- 前缀。触发词至少两个字符且不含空白。version 是插件版本，apiVersion 是通信协议版本。Toolbox 3.2 支持在 capabilities 中按需声明 settings、quickAction、search 和 acceptsText，插件自行管理业务设置。", demoManifest(storePlatform)},
		{"04   声明权限", "按实际用途在 permissions 数组填写 SDK 权限名。示例不需要额外权限。声明用于安装前告知用户，无法限制程序实际访问。下面列出可用权限。", ""},
		{"05   编译并压缩", "针对当前平台 " + storePlatform + " 构建。macOS 用终端，Windows 用 PowerShell。entry 必须指向压缩包中的程序，勿额外套一层目录。重新打包前移走旧 ZIP。", build},
		{"06   导入与调试", "在「插件开发」中选择「添加项目」调试源码，或通过「插件商店 → 安装本地插件」安装 demo.zip。在启动器输入 demo 并回车，打开「运行日志」查看 custom-demo 的“示例插件已运行”。可重新导入同版本调试。", ""},
		{"07   排查常见错误", "找不到入口时检查 ZIP 根目录与路径大小写。平台不匹配时检查 CPU 架构。握手失败时检查 apiVersion 和 stdout 输出。关闭窗口并等待任务完成后再替换。新版无法运行时可重新导入旧 ZIP。", ""},
	}
	for i, s := range steps {
		ui.Column(c.Key(s.title)).Gap(8).Padding(16).Background(colCard).Radius(16).Border(1, colLine).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.title).FontSize(15).Bold()
				if s.code != "" {
					ui.Spacer(c)
					if ghostBtn(c, "复制代码").Label("复制" + s.title).Clicked() {
						c.WriteClipboard(s.code)
					}
				}
			})
			ui.Text(c, s.body).FontSize(13).TextColor(colTextSoft)
			if s.code != "" {
				ui.Column(c).Padding(12).Radius(8).Background(colBgSoft).Children(func() {
					for line := range strings.SplitSeq(s.code, "\n") {
						ui.Text(c, line).FontSize(12)
					}
				})
			}
			if i == 3 {
				customPermissions(c)
			}
		})
	}
}

func customPermissions(c *ui.Context) {
	ui.Scroll(c.Key("permission-list")).Height(148).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			for _, p := range sdk.Permissions {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, p.Name).Width(178).FontSize(12).TextColor(colAccentStr)
					ui.Text(c, p.Label).FontSize(12).TextColor(colTextSoft)
				})
			}
		})
	})
}
