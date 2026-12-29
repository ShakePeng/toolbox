# Toolbox 插件 SDK

原生插件是独立的可执行文件，通过标准输入输出与宿主通信。SDK 在 [toolbox/sdk](https://github.com/ShakePeng/toolbox/tree/main/sdk) 维护，在宿主仓库以 `sdk/vX.Y.Z` 标签发布。宿主通过 `go.mod` 的 `replace` 指向 `./sdk`，插件仓库通过 `go.work` 的 `replace` 引用本地 SDK。

外部作者在插件模块目录执行以下命令。

```bash
go get github.com/ShakePeng/toolbox/sdk@v0.1.1
```

## 协议

`APIVersion = 1`。插件启动后先写出协议版本号完成握手，随后逐条读取宿主发来的 `Command`，写出 `Reply`。标准输出只传协议消息，日志一律写标准错误；启动失败或协议不符时宿主会回退到内置功能或提示插件不可用。

```go
type Command struct {
    Data   json.RawMessage `json:",omitempty"`
    Action string
    Light  bool
    Args   []string
}

type Reply struct {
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

最小可运行插件见插件仓库的 `plugins/example`：它只实现 `open`、`theme`、`status` 三个命令，展示标题、窗口、主题同步和回复字段的用法。用仓库随附的开发工具生成和运行插件：

```bash
go install github.com/ShakePeng/toolbox-plugins/cmd/toolbox-plugin@latest
toolbox-plugin init -name "我的插件" my-plugin
cd my-plugin
toolbox-plugin run
```

工具会把构建结果写入宿主的 `dev-plugins/` 并监听源码改动热重载；开发版 `Toolbox V3 Dev` 默认开启开发模式，正式版 `Toolbox` 需以 `--dev`（或 `TOOLBOX_DEV=1`）启动。在插件仓库根目录也可以直接 `go run ./cmd/toolbox-plugin run example`。

完整步骤、打包和审核说明见插件仓库 `README.md` 的「阶段 8 · 插件开发者指南」。
