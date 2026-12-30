# 用 Toolbox SDK 开发自定义插件

本指南面向编写插件的 AI 助手。目标是在用户的插件项目中完成需求，交付可导入 Toolbox 的单平台 ZIP。SDK 模块缓存仅供阅读。遵守用户项目的规则，保留已有模块、代码和本地 replace。不要编辑模块缓存或宿主源码。

## 1. 确认环境

- 先明确插件的输入、输出和目标平台。默认用当前支持的平台，涉及不明确的文件覆盖、隐私数据外发或系统操作时先确认。
- 使用 Go 1.27.3 或更高版本。执行 `go version` 和 `go env GOOS GOARCH`。当前支持 macOS Apple Silicon 和 Windows x64，一份 ZIP 只含一个平台。
- 空目录可执行以下命令。已有模块跳过初始化，有可用 SDK 时先检查项目固定的版本。不要对已有项目做无关升级。

```sh
go mod init demo
go get github.com/ShakePeng/toolbox/sdk@v0.2.0
go list -m -f '{{.Dir}}' github.com/ShakePeng/toolbox/sdk
```

在输出目录阅读 README.md、protocol.go、manifest.go、package.go。分类和权限以同目录的 categories.json、permissions.json 为准。保留 go.mod、go.sum、main.go、manifest.json 在项目根目录。只把清单、程序及必要资源打入 ZIP。

## 2. 实现通信和业务

以下 main.go 是可运行的日志示例。交付时将 open 分支替换成用户需要的业务，并让用户看到结果。

```go
package main

import (
    "log"
    "os"

    "github.com/ShakePeng/toolbox/sdk"
)

func main() {
    err := sdk.Serve(os.Stdin, os.Stdout, func(c sdk.Command) sdk.Reply {
        switch c.Action {
        case "open":
            c.Logger().Info("示例插件已运行")
        case "status", "theme":
            // 这个示例没有窗口或后台任务。
        default:
            return sdk.Reply{Error: "不支持的命令"}
        }
        return sdk.Reply{}
    })
    if err != nil {
        log.Fatal(err)
    }
}
```

- 由 sdk.Serve 完成版本握手和逐条 JSON 通信。不要自行再写握手，不要用 fmt.Println 打印到 stdout。用 c.Logger() 记录必要信息，避免日志和错误提示泄露密钥、文件内容或用户输入。
- 首次触发启动进程，后续 open 可复用同一进程。按需读取 c.Args 并检查数量；需要文本参数时声明 acceptsText，接收选中文件时声明 selectionCount。不要假定宿主提供官方插件的私有参数或凭据。
- status 如实返回 sdk.Reply{Busy: ..., Visible: ...}，供宿主判断能否更新、卸载。theme 按 c.Light 更新主题。业务错误通过 Reply.Error 返回简短可操作的信息。宿主关闭管道后释放资源并退出。
- open 调用有 10 秒超时，状态查询有 4 秒超时。长任务在后台执行，及时回复并维护 Busy，保护共享状态，避免阻塞命令循环。

### Toolbox 3.2 的可选能力

使用 SDK v0.2.0 时，先按需求选择能力。在 manifest.json 根对象加入所需字段，设置 `"minHostVersion": "3.2.0"`，保留 `"apiVersion": 1`。例如仅提供独立设置窗口时使用 `"capabilities": {"settings": true}`。

- `settings` 为 true 时，处理 `settings` 命令，打开或聚焦插件自己的设置窗口。插件保存业务配置，宿主管理启停、触发词与快捷键。
- `quickAction` 填写按钮文案，例如“打开工具”。收到 `quickAction` 时执行对应操作。没有独立操作就省略该字段。
- `acceptsText` 为 true 时，通过 `open` 的 Args 接收文本。交互式搜索用 `search`，仅在输入触发词和空格后接收查询。检查 Args 长度，允许空查询。
- `search` 为 true 时，处理 `search` 并返回 `sdk.Reply{Results: []sdk.SearchResult{...}}`。每条结果提供 ID、Title 和可选 Subtitle。处理 `execute` 时检查 Args[0] 是否为当前有效的结果 ID，过期时返回错误。禁止把传入的 ID 直接拼成系统命令。
- 首条业务命令可能是 `settings`、`quickAction` 或 `search`。不要依赖先收到 `open`。验证所有已声明入口和窗口关闭后的状态。通用插件不能用 Reply.Data 任意调用其他插件。
- 本地调试在「插件开发」中添加包含 manifest.json 和 go.mod 的项目目录。确认信任后由 Toolbox 编译并监听变更，插件无需实现构建或热重载。分发时仍要提供单平台 ZIP。

## 3. 需要窗口时使用 MyGo

无窗口插件无需引入 UI 依赖。有窗口时可参考 [官方示例](https://github.com/ShakePeng/toolbox-plugins/tree/main/plugins/example)。与当前宿主配套的 MyGo 版本为 v0.8.3。按项目固定版本核对源码与 API，使用 MyGo 原生控件。

- 主线程运行 mygo.App.Run()。在 WhenReady 中建立初始隐藏窗口，另起 goroutine 运行 sdk.Serve。处理命令时通过 mygo.RunOnMain 操作窗口，回调内使用 defer c.Recover(&reply) 保护具名回复。管道关闭时退出应用。
- open 时显示并聚焦窗口，重复调用复用窗口。按实际状态填写 Visible、Focused、Busy、Light。独立窗口显式使用 ui.Themed。
- 构建视图时只读取状态。点击、输入等事件触发副作用。不要持久化 ui.Element 或捕获过期控件。需要身份时用稳定 key 和 ui.Handle。耗时任务放到后台，结果经窗口 Update 回到主线程。
- MyGo 示例可用 go tool mygo build 构建。保留完整应用目录及签名，清单入口按实际产物填写，不要直接套用下面无窗口示例的程序名。

## 4. 编写独立包清单

以下 manifest.json 对应 macOS 日志示例。自定义插件使用 sdk.PackageManifest，内嵌 sdk.Manifest 的字段平铺在根对象。不要使用商店 index.json 或开发热重载清单替代。

```json
{
  "id": "demo",
  "name": "插件示例",
  "description": "在运行日志中写入一条消息",
  "category": "other",
  "keyword": "demo",
  "apiVersion": 1,
  "version": "1.0.0",
  "platform": "darwin-arm64",
  "entry": "Demo.app/Contents/MacOS/Demo",
  "permissions": []
}
```

- 为实际项目选稳定且唯一的 id，以小写字母开头，只含小写字母、数字和连字符，最多 64 字符。宿主自动加 custom- 前缀。name 必填，keyword 至少两个字符且不含空白。author 可选，请勿虚构作者。
- 自定义插件只支持原生程序，省略 type。category 使用 categories.json 中的一个 id。permissions 按真实用途列出权限 id，禁止未知项和重复项。权限声明只用于提示，宿主没有系统级沙箱，敏感操作仍需遵守平台授权要求。
- apiVersion 使用协议版本 1。插件 version 和可选 minHostVersion 使用三段数字，不带 v。平台与 entry 必须对应，使用相对路径和正斜杠。Windows 需同时改为 windows-amd64 和 demo.exe。
- 用 encoding/json 解析为 sdk.PackageManifest 后调用 Validate() 并处理错误。这个检查只覆盖清单，仍需检查二进制架构和实际文件。

## 5. 构建和打包

在项目目录执行 gofmt、go test ./... 和 go vet ./...。下方命令用于空目录示例，确保目标 ZIP 是新文件，避免混入旧产物。勿打包源码、凭据、配置、符号链接或上层文件夹。

macOS Apple Silicon，终端：

```sh
mkdir -p Demo.app/Contents/MacOS
go build -o Demo.app/Contents/MacOS/Demo .
zip -r demo.zip manifest.json Demo.app
unzip -l demo.zip
```

Windows x64，PowerShell：

```powershell
go build -ldflags="-H windowsgui" -o demo.exe .
Compress-Archive -Path manifest.json,demo.exe -DestinationPath demo.zip
tar -tf demo.zip
```

## 6. 验收和排错

- 检查 ZIP 根目录直接包含 manifest.json，entry 与包内程序大小写完全一致。ZIP 不超过 128 MiB，解压总量不超过 512 MiB，最多 4096 项，清单不超过 256 KiB。禁止重复路径、绝对路径和 .. 越界。
- 在可用的目标平台验证宿主「插件商店 → 安装本地插件」，确认安装后不自动启动。用触发词运行两次，验证实际业务结果。日志示例在「运行日志」中检查 custom-demo。不要未经用户同意替换已安装的插件。
- 无法导入时检查清单、平台和入口。握手失败时检查程序启动错误、stdout 杂音和协议版本。无法替换时检查窗口与任务状态。支持同版本重装和手动导入旧包。
- 交付时说明 ZIP 路径、目标平台、触发词、声明的权限和验证结果。分别说明实际执行的测试、编译和宿主运行情况，未实测的平台要明确标出。
