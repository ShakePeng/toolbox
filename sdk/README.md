# Toolbox 插件 SDK

原生插件是独立的可执行文件，通过标准输入输出与宿主通信。SDK 在 [toolbox/sdk](https://github.com/ShakePeng/toolbox/tree/main/sdk) 维护，在宿主仓库以 `sdk/vX.Y.Z` 标签发布。宿主通过 `go.mod` 的 `replace` 指向 `./sdk`，插件仓库通过 `go.work` 的 `replace` 引用本地 SDK。

## 使用 AI 开发

在 Toolbox 的「插件开发」页面点击「复制 AI 提示词」，粘贴到编程助手并补充需求。也可在安装 SDK 后执行 `go list -m -f '{{.Dir}}' github.com/ShakePeng/toolbox/sdk`，让助手读取输出目录下的 [AGENTS.md](AGENTS.md)。仅安装依赖不会自动加载这份指南。

## 自定义插件 ZIP

在空目录创建模块。以下示例使用 SDK v0.2.0。联调本地源码可用 `go mod edit -replace=github.com/ShakePeng/toolbox/sdk=../toolbox/sdk`，路径按实际目录调整。

```bash
go mod init demo
go get github.com/ShakePeng/toolbox/sdk@v0.2.0
```

将下面内容保存为 main.go。首次调用时写入运行日志，返回空回复表示命令完成。窗口插件应在 status 时填写 Visible 和 Busy，以免使用中被替换。

```go
package main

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
}
```

将 manifest.json 放在 ZIP 根目录。独立包沿用下方原生清单字段，额外要求 version、platform 和 entry，可选 minHostVersion。两个版本字段均为三段数字。原始 ID 最长 64 个字符，宿主自动加 custom- 前缀。不要在清单里添加此前缀。配置型插件只适用于官方渠道。

```json
{
  "id": "demo",
  "name": "插件示例",
  "author": "示例作者",
  "description": "在运行日志中写入一条消息",
  "keyword": "demo",
  "category": "other",
  "apiVersion": 1,
  "version": "1.0.0",
  "platform": "darwin-arm64",
  "entry": "Demo.app/Contents/MacOS/Demo",
  "permissions": []
}
```

macOS Apple Silicon 运行以下命令。打包前移走旧 ZIP。

```bash
mkdir -p Demo.app/Contents/MacOS
go build -o Demo.app/Contents/MacOS/Demo .
zip -r demo.zip manifest.json Demo.app
```

Windows x64 将 platform 改为 windows-amd64，将 entry 改为 demo.exe，在 PowerShell 运行以下命令。

```powershell
go build -ldflags="-H windowsgui" -o demo.exe .
Compress-Archive -Path manifest.json,demo.exe -DestinationPath demo.zip -Force
```

打开「插件商店 → 安装本地插件」导入 demo.zip，在启动器运行 demo，检查运行日志中的 custom-demo。宿主只在用户调用时启动程序。升级、同版重装和降级均需手动导入。安装后运行失败时可重新导入旧 ZIP。

包最多 128 MiB，解压总量不超过 512 MiB，最多 4096 项，清单最多 256 KiB。使用包内相对路径和正斜杠，禁止链接、重复路径和越界访问。宿主检查入口平台、协议版本和权限声明，不验证作者身份，不提供系统级沙箱。安装前请确认来源可信。

## 协议

`APIVersion = 1`。插件启动后先写出协议版本号完成握手，随后逐条读取宿主发来的 `Command`，写出 `Reply`。标准输出只传协议消息，日志一律写标准错误；启动失败或协议不符时宿主提示插件不可用。

```go
type Command struct {
	TraceID string          `json:"traceId,omitempty"`
	Data    json.RawMessage `json:",omitempty"`
	Action  string
	Light   bool
	Args    []string
}

type SearchResult struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
}

type Reply struct {
	Aliases  []string        `json:"aliases,omitzero"`
	Results  []SearchResult  `json:"results,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Busy     bool
	Settings bool
	Visible  bool
	Focused  bool
	Light    bool
	Error    string
}
```

`Action` 由宿主与插件约定，例如 `open`、`theme`、`status`，但每个插件自己处理自己的 `Action`；`Args` 是通用字符串参数（如选中的文件路径、待翻译文本），`Data` 用于结构化数据（如图片压缩参数、翻译服务配置）。全部 UI 操作必须经 `mygo.RunOnMain` 切回主线程。

## 清单

`manifest.json` 描述插件，打包后随安装包和索引一起分发给宿主：

| 字段 | 说明 |
| --- | --- |
| `id` | 小写字母开头的 `[a-z0-9-]`，最长 64 个字符 |
| `name` | 展示名称 |
| `keyword` | 启动器触发词，至少两个字符、不能有空白；用户可在功能中心设置里覆盖 |
| `hotkey` | 可选，建议的全局快捷键（如 `Alt+Shift+D`），最长 64 个字符且不能有空白；用户可在功能中心设置里覆盖或清除 |
| `apiVersion` | 必须为 `1` |
| `description` | 可选，商店描述 |
| `iconSVG` | 可选，内置 SVG 图标 |
| `type` | 留空为原生插件；`search`（仅 `web-search`）或 `project`（`vscode` / `trae` / `fork`）为配置型插件，由宿主执行，不分发可执行文件 |
| `label` / `gitOnly` | 项目启动工具的显示名与是否只列 Git 仓库 |
| `presets` | 搜索插件预设的搜索引擎 |
| `acceptsText` | 命令接受文本参数 |
| `selectionCount` | 需要选中的文件数量 |
| `author` | 可选，作者或发布方，最长 64 个字符 |
| `permissions` | 可选，声明的系统能力，见下节 |

## 权限

宿主没有系统级沙箱。`permissions` 的约束力来自两处：商店在安装前展示权限说明；打包脚本检查源码是否用到了未声明的常见系统能力。

[权限字典](permissions.json) 定义 34 项能力。按实际用途填写 `permissions`，例如录音插件声明 `["files", "microphone"]`。声明不会自动申请权限或提供宿主接口。由实际调用系统能力的一方在首次使用时处理授权和拒绝。更新确认框单独标出新增权限。

下表列出已有源码检查覆盖的常见接口，其余能力需要人工审核。

| 名称 | 含义 | 常见触发接口 |
| --- | --- | --- |
| `clipboard` | 读写剪贴板 | `mygo.Clipboard` |
| `files` | 选择并读写本机文件 | `mygo.Dialog.Open/Save`、`DroppedFiles`、`os.UserHomeDir` |
| `network` | 访问网络 | `net/http`、`mygo/netproxy`、内嵌远程网页 |
| `screen` | 读取屏幕内容和窗口列表 | `CapturePage`、`CGWindow*`、`screencapture` |
| `openExternal` | 用其他应用打开链接或文件 | `mygo.Shell.OpenExternal/OpenPath` |
| `accessibility` | 读取其他应用中的选中文本 | `AXUIElement`、`AXIsProcessTrusted` |

配置型插件由宿主代为执行，不能声明权限。清单里出现未知权限、重复权限都会被宿主和打包脚本拒绝。插件进程不继承宿主的环境变量，只保留 `HOME`、`USER`、`LOGNAME`、`TMPDIR`、`LANG`、`LC_ALL`、`LC_CTYPE`、`TZ`、`PATH` 以及 Windows 需要的 `SystemRoot`、`windir`、`USERPROFILE`、`LOCALAPPDATA`、`APPDATA`、`TEMP`、`TMP`、`COMSPEC`、`PATHEXT`，并附加 `TOOLBOX_PLUGIN_MODE=store|dev`。

## 模板与开发

最小可运行插件见插件仓库的 `plugins/example`：它只实现 `open`、`theme`、`status` 三个命令，展示标题、窗口、主题同步和回复字段的用法。用仓库随附的开发工具生成插件：

```bash
go install github.com/ShakePeng/toolbox-plugins/cmd/toolbox-plugin@latest
toolbox-plugin init -name "我的插件" my-plugin
cd my-plugin
go mod tidy
```

Toolbox 3.2 起，在「插件开发 → 添加项目」选择包含 `manifest.json` 的项目根目录。原生项目需安装 Go 并备好模块依赖。确认信任后，保存源码会自动编译，窗口和任务结束后生效。停止调试恢复安装版，重启需再次确认。移除项目只解除关联。仅加载可信源码，插件以当前用户权限运行。

完整步骤见插件仓库 README。

### 管道回复数据

`sdk.Reply.Data` 是可选 JSON 数据，未设置时省略，协议版本仍为 1。宿主仅处理约定操作的回复，不接受任意跨插件调用。官方划词翻译通过宿主向 AI 供应商请求翻译，不接收供应商 API Key。

## Toolbox 3.2 原生插件能力

SDK v0.2.0 支持在清单中按需声明 `capabilities`。使用这些能力时将 `minHostVersion` 设为 `3.2.0`，协议版本 `apiVersion` 仍为 1。旧插件无需补齐可选字段。

```json
{
  "minHostVersion": "3.2.0",
  "capabilities": {"settings": true, "quickAction": "打开工具", "search": true}
}
```

- 齿轮弹框由宿主管理触发词、快捷键。声明 `settings` 后，插件响应同名命令，自行打开原生设置窗口并保存配置。声明 `quickAction` 后，按钮使用该字符串，点击发送同名命令。
- 声明 `search` 后，输入完整触发词和空格会发出 `search`，`Args[0]` 为查询文本。返回 `Reply.Results`，每项包含临时标识 `ID`、标题 `Title` 和可选说明 `Subtitle`。用户选中后收到 `execute`，按 `Args[0]` 在当前结果中查找。不要将传入标识直接作为系统命令。
- 只需要接收文本的插件可以声明 `acceptsText`，继续通过 `open` 接收参数。兼容原有顶层字段。
- 设置和任务运行期间，`status` 必须准确报告 `Visible` 与 `Busy`。搜索进程连续空闲五分钟后由宿主检查并回收。通过 `theme` 同步外观。
