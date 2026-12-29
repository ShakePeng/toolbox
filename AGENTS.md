# AGENTS.md

本文件是本仓库面向 AI 编码代理（Claude Code、Codex 等）的统一规则来源，描述在此代码库中工作时需要遵守的约定。`CLAUDE.md` 只保留一行 `@AGENTS.md` 跳转，新增或修改规则一律写在本文件。

## 项目概况

Toolbox 是一个用 Go + [MyGo](https://github.com/egoist/mygo) 构建的原生桌面工具箱（无 webview、无前端框架），发布 macOS（Apple Silicon）与 Windows 两个平台。2.0 起启动器是主入口：应用只驻留托盘，快捷键唤起浮窗，应用、文件、内置命令都从这里执行，主窗口降级为「功能中心」设置界面。

- **启动器**：按快捷键唤起搜索浮窗，按名称筛选已安装应用和常用目录中的文件，上下键切换、回车打开。
- **内置命令**（`launcher_commands.go` 一张表驱动）：图片压缩（`tiny`）、重建索引、AI供应商、设置、检查更新、退出。
- **图片压缩**（`image_compress*.go`）：`tiny` 唤起独立可拖动窗口，批量本地压缩 PNG / JPEG / WebP，或走 TinyPNG 云；支持另存、确认后覆盖和 ZIP 打包。
- **截图标注**（`plugins/screenshot` 插件提供，宿主只转发调用、不保留内置实现）：冻结整屏 → 框选 → 矩形/椭圆/直线/箭头/画笔/文字/马赛克标注 → 复制、保存 PNG 或贴图。只走独立快捷键 + 托盘入口，不是启动器命令。截图覆盖层、悬停选窗、标注和贴图窗口都在插件仓库的 `plugins/screenshot`。
- **划词翻译**：在任意应用选中文本，按快捷键读取选区，并发请求百度、Google 和「AI 翻译」（从 AI供应商 里选择模型），在浮窗里并排对照。只走快捷键 + 托盘入口；功能中心另有「翻译剪贴板」按钮走 `translateText`，不读选区。

V3 宿主业务保留在根目录 `main` 包，`internal/plugin` 管理进程和开发目录监听，`sdk/` 为独立 Go Module（`github.com/ShakePeng/toolbox/sdk`，本地用 replace 指向 `./sdk`），测试需单独执行。界面文案、代码注释、提交信息统一用中文。

## 技术栈与依赖

| 项 | 说明 |
| --- | --- |
| Go | `go.mod` 要求 1.27.3，MyGo 以 `tool` 指令固定（`go tool mygo`） |
| UI | `github.com/egoist/mygo/ui`，即时构建式原生 UI |
| 系统调用 | `github.com/ebitengine/purego`（macOS CoreGraphics / Accessibility / AppKit、Windows GDI） |
| 更新 | `mygo/plugins/updater` + `updater/native`，从 GitHub Release 下载并校验签名 |
| 权限 | `mygo/plugins/permissionflow`（宿主只检查辅助功能；屏幕录制权限由截图插件自行申请） |
| 网络 | `mygo/netproxy`（按服务开启系统代理） |

仓库内的 MyGo 维护指南 `.agents/skills/mygo-maintenance/SKILL.md` 是改 UI 前必读的规则来源；升级 MyGo 前先用 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 找到源码核对 API。

## 常用命令

```bash
# 开发
# Windows 开发版统一用 MyGo 构建并启动，确保 EXE 内嵌任务栏图标，避免直接用 go build 启动。
go tool mygo build -platform windows/amd64 -skip-installer
Start-Process -FilePath '.\build\windows-amd64\Toolbox V3.exe' -ArgumentList '--dev'
go tool mygo dev                       # 开发模式，改 Go 代码后自动重建
bash scripts/dev.sh                    # macOS：用固定签名身份跑 dev（先执行 scripts/macos-signing.sh）

# 测试
go test ./...                          # 全部测试
go test -run TestFormatHotkey -v .     # 单个测试（根目录就是唯一包）
go test -race ./...                    # 改共享状态时
CGO_ENABLED=0 go test ./...            # 与 CI 的 test job 一致
RENDER=1 go test -run TestRenderSnapshots -v   # 渲染页面快照到 /tmp/toolbox_render

# 静态检查
go tool mygo vet .                     # MyGo 生命周期/goroutine 捕获检查（CI 用）
go vet ./...                           # release.sh 用
GOOS=windows go build ./...            # 本机验证 Windows 平台文件能编译（不能运行）

# 构建与发布
go tool mygo build -platform "darwin/arm64,windows/amd64" -sign "Toolbox Local Dev" -upload
scripts/release.sh                     # 发版前检查（dry-run）
scripts/release.sh --push              # 打 tag 并推送，触发 GitHub Actions
```

没有独立 lint 配置；`gofmt` + `go vet` 就是格式/静态检查基线。Windows 专属代码（`selection_windows.go`）带构建标签，本地只能在 Windows 上跑测试。

## 架构

### 单包结构与启动流程

入口 `main.go`：

V3 开发期间，先设置应用名称 `Toolbox V3 Dev`，再申请锁。打包标识为 `com.example.toolbox.v3`，热更新包再加 `.dev`。配置和日志按应用名隔离。编译期 `v3Development` 只决定开发构建身份：应用名、不装配更新器、不迁移 2.x 配置。运行期 `devMode = v3Development || devRequested(os.Args[1:], os.Getenv)`（见 `modules.go`）决定是否开启 `dev-plugins` 监听、本地插件页和空默认快捷键；`devRequested` 只认 `--dev`（`--` 之前）或 `TOOLBOX_DEV=1`，不得写入配置或提供界面开关，避免普通用户误开本地二进制加载。开发版不装配更新器，不允许发到正式通道。阶段 7 切回正式身份时须同步恢复更新、默认快捷键和发布检查。

1. `newApp()` 创建全局状态，取得单实例锁；第二实例由 `OnSecondInstance` 唤起已有窗口。
2. `SetLanguages("zh-Hans")`：项目没有 i18n 语言目录，不显式声明时 MyGo 自带的托盘/更新文案会回落英文。
3. `mygo.Use(updaternative.Plugin)` 装配更新插件；`a.updatesOn = true` 是后续更新逻辑的开关。
4. `setupLogging()` 必须在 `Run()` 之前。宿主日志写入 `PathLogs/toolbox.log`，插件 stderr 按 ID 写入 `PathLogs/plugins/<id>.log`。由 `log_store.go` 异步写入，运行时按 5 MB 轮转，退出前排空队列。
5. 主窗口关闭只隐藏（`OnClose` 里 `PreventDefault`）；`OnBeforeQuit` 设置 `quitting`，退出时才真正放行关闭。
6. `ready()` 里加载配置、创建主窗口（`StateKey: "main"` 记住位置尺寸）、托盘、全局快捷键，并在开机自启时把 `LaunchAtLogin` 与 `mygo.App.OpenAtLogin()` 对账落盘。
7. 主窗口只在「非登录拉起 + 未完成引导」时显示：`showMain := shouldShowMainOnLaunch(openedAtLogin, a.settings)`，`Hidden` 必须在 `NewWindow` 就写对——`NewWindow` 在 `Hidden:false` 时会自己 `settleShow`，只跳过末尾的 `Show()` 挡不住。隐藏主窗口时同时 `Dock.Hide()`。`hideMain()` 会顺手把 `HasCompletedOnboarding` 置 true，避免关窗后下次又弹。

托盘：左键打开功能中心（`showMain`），右键弹菜单（打开启动器、功能中心、划词翻译、区域截图、图片压缩、检查更新、退出）；Linux 的 AppIndicator 只支持菜单，因此只 `SetMenu`。托盘菜单项的快捷键由 `refreshTrayShortcuts` 在每次弹出前同步。二实例走 `showLauncher()`（幂等显示，不能 toggle 掉已开的浮窗）。

### 窗口模型

宿主里只剩两种窗口，都是 MyGo 原生窗口；截图覆盖层与贴图窗口在 `plugins/screenshot`，翻译浮窗在 `plugins/translate`，图片压缩窗口在 `plugins/image-compress`：

| 窗口 | 特征 | 生命周期 |
| --- | --- | --- |
| 主窗口 | 普通窗口，关闭即隐藏 | 全局唯一，常驻 |
| 启动器浮窗 | 无边框、透明、置顶、失焦自动隐藏、屏幕上部居中 | 全局复用一个 `launcherSession`，关闭插件时 `dispose` |

`app` 只持有 `launcher` 引用；关闭插件或退出路径要保证引用被清理，否则下次无法重新打开。独立窗口不会自动继承主窗口主题，必须显式包 `ui.Themed`。主窗口和启动器在构建时用 `defer a.usePalette()()` 限定色板作用域，再应用 `a.windowTheme()`。

### UI 构建规则（最关键）

`app.view` 是根视图，所有界面由 `ui` 的即时构建 API 组成。必须遵守 MyGo 的生命周期约束：

- **不要把 `ui.Element` 或 parts 存进 app 状态**。它们在下次 build pass（甚至同一帧的下一次 pass）后失效。需要持久身份时用 `ui.Handle` + `.Bind(&handle)`；有状态控件用 `c.Key(key)` 声明稳定 key。
- 一次事件可能触发多次重建，**副作用只能写在 `OnClick` / `Changed` / `Clicked()` 等已处理回调里**，不能写在无条件执行的渲染路径上（否则重复保存、重复请求）。
- 慢 I/O 放 goroutine，结果通过 `win.Update(func(){...})` 回主线程。异步结果要用序号或状态判断丢弃过期数据（翻译浮窗的 `reqID` 是范例）。
- 控件几何在输入回调里通过 `handle.Bounds(c)` 读，不要捕获元素再查询。
- `ui.Cmd` 在 macOS 是 Command，在 Windows/Linux 等于 Ctrl；`hotkey.go` 里专门避免非 macOS 输出 `Cmd`，否则会被解析成 Win 键导致注册失败。

主界面结构：侧栏（品牌 + 导航）+ 内容区。`section` 由 `visibleSections` 提供，包含功能中心、插件商店（本地调试时为本地插件）、自定义插件、内置命令、AI供应商、运行日志和设置；翻译、截图、启动器没有独立页面，配置都收在功能中心里。

功能中心（`overviewSection`）依次展示标题、启动器快捷键与打开按钮（`launcherHero`）、首次引导（`welcomeCard`）、九张功能卡片（`homeFeaturesGroup`）和可折叠的内置命令（`homeCommandsSection`）。

`homeFeaturesGroup` 默认一行三张卡片，内容宽度不足 720 时一行两张（`homeFeature` 描述符 + `homeFeatureCard`），顺序是划词翻译、截图标注、图片压缩、网页搜索、应用搜索、文件搜索、VS Code、Trae、Fork；末行空位用与卡片相同内边距和边框的 Box 占位。卡片不可点击展开：右侧开关负责启停，需要配置的项在开关前有一个齿轮按钮（`c.Key("home-gear-"+id)`，Label 为「某功能设置」），点齿轮打开 `featureModalView` 的弹框，内容由 `featureSettingsBody` 按 id 渲染（翻译是快捷键、目标语言、macOS 权限条、翻译服务列表和「翻译剪贴板」；截图是快捷键和「立即截图」按钮，屏幕录制权限由截图插件自己检查和申请，宿主不再显示这一项权限条；VS Code / Trae / Fork 是触发词 + 项目文件夹）。应用搜索、文件搜索没有配置项，也就没有齿轮，加载状态（`launcherAppStatus` / `launcherFileStatus`）常显在描述下面一行小字。

功能中心没有 AI 供应商和应用与更新卡片（入口分别是侧栏和设置页）。配置弹窗只剩启动器快捷键一种，由 `app.configModal`（空 | `launcher-hotkey`）驱动，`openConfigModal` 统一入口；功能设置弹框由 `app.featureModal`（空 | 功能 id）驱动，`openFeatureModal(id)` 是统一入口（翻译浮窗的「打开设置」走这里）。弹框都挂在根视图、内容区之外，并且**渲染顺序即层级**：`featureModalView` 必须排在 `providerModal` 前面，否则从翻译设置里打开的供应商编辑弹框会被压在下层点不到。

响应式规则：窗口宽 `<980` 视为紧凑（侧栏 188、内边距 24），内容宽度封顶 1120；设置弹框共用 `settingsHeader`，常规设置项用 `settingsRow` 左侧标签、右侧控件，长列表在弹框内滚动。主题在「设置 → 外观」切换，`Settings.LightTheme` 默认关闭。设置弹框继承当前窗口主题，组件统一使用 `theme.go` 的色板。截图蒙层保留独立深色主题。

### 状态与配置

- 配置路径是 `mygo.App.Path(PathUserData)/config.json`，模型在 `model.go`（camelCase，对齐原 Tauri 项目的配置结构），读写与迁移在 `config.go`。
- `loadConfig`：文件不存在时写默认配置；解析失败回退默认值并记录 `loadErr`，不阻塞启动。
- `migrateConfig` 负责：补 `schemaVersion`、补默认快捷键、非 macOS 去掉旧版误录的 `Cmd`、补 `TargetLang`、补 OpenAI 默认 Base URL、重算 `Configured`。迁移必须逐级判断：v1→v2 给启动器搜索源补 `true`，v2→v3 给 VSCode 命令补 `code`，v3→v4 给 Fork 命令补 `fork`，v4→v5 给 Trae 命令补 `trae`；v5→v6 只新增网页搜索字段、v6→v7 只新增 AI 供应商字段，零值即可；v8→v9 把旧 OpenAI 翻译配置迁成 AI 供应商，v9→v10 把启动器变主入口（补 `Hotkeys.Launcher`、打开截图/翻译、老用户标记已完成引导），v10→v11 新增图片压缩默认值（本地引擎、JPEG/WebP 质量 80、PNG 优化、最长边 0），v11→v12 只给图片压缩补独立开关并默认打开、保留已有参数，v12→v13 把 PNG 的 `pngOptimize` 勾选框换成 0–6 的 `pngLevel`（勾选过映射 6、未勾选映射 0，旧字段读进 `LegacyPNGOptimize` 后清空），v13→v14 补图片压缩触发词 `tiny`，v14→v15 把 `pngLossy` 补成开启（老配置只做过无损压缩，切图基本压不动），v15→v16 给 `cloudConcurrency`（云端并发张数）补默认值 3，v16→v17 给 `quotaRefreshHours`（额度刷新间隔）补默认值 6（v17 之后该字段的 0 是用户主动关闭，只有迁移能补默认），这些判断都必须在统一改写 schemaVersion 之前。不能统一用 `< configSchemaVersion`，否则 v2 用户显式关闭的搜索源会被覆盖。`LauncherEnabled` 字段已删除，启动器不可关闭。`persist()` 必须写 `configSchemaVersion`。
- 写入是原子的：先写 `.tmp` 再 `rename`，权限 `0600`。
- **设置弹窗没有保存按钮**，快捷键、目标语言、开关等改动立刻 `persist()`；测试 `TestManualSaveButtonsRemoved` 会守住这个约定。
- **翻译凭据和 AI 供应商的 API Key 目前明文存在 config.json**（原版用系统钥匙串），代码注释已标为后续迁移项。新增字段时不要假设已有加密。
- `AISuppliers` 是独立于翻译插件的供应商列表（OpenAI 兼容：名称、Base URL、API Key、模型列表、启用状态），配置结构在 `model.go`，页面与弹窗在 `ai_suppliers.go`。添加/编辑共用 `aiSupplierModal`；模型通过 `GET {BaseURL}/models` 获取后多选（`fetchAISupplierModels` 是包级变量，测试可替换），也支持手动添加；请求使用 `newHTTPClient(false)` + Bearer API Key，超时 15s。划词翻译的「AI 翻译」通过 `Provider.SupplierID + Model` 引用这里的供应商和模型，发送请求前由 `resolveProvider` 填入 Base URL 与 API Key；供应商被删除或停用后该服务自动变为未配置。

### 截图（插件）

截图覆盖层、屏幕捕获、悬停选窗、标注、贴图窗口和屏幕录制权限检查全部在插件仓库的 `plugins/screenshot`（文件名沿用 `capture*.go`、`capture_hover_*.go`、`marks.go`、`pin.go`、`perm_screen_*.go`），宿主不保留内置实现。宿主只负责入口与转发（`native_tools.go`）：

- 功能中心卡片、托盘项 `tray-capture` 和截图快捷键只在 `a.plugins["screenshot"] != nil` 时显示或注册；卸载后隐藏卡片与托盘项、注销快捷键。
- `startCapture` 先收起翻译浮窗，再走 `captureWithPlugin`：通过插件管道发送 `open`（Args 为空）。插件未安装时提示从插件商店安装，启动或调用失败时只提示错误，不回落任何内置路径。
- 插件内如何实现冻结画面、选区和贴图，见插件仓库内同名文件与文档；宿主只需要保证插件窗口、任务空闲时才能更新或卸载（`store.go` 的 `changePlugin`）。

### 划词翻译

**读取选区**（`selection_*.go`）：

- macOS 优先走 Accessibility：`readSelectedTextAX` 依次尝试系统级焦点元素、焦点应用、按前台 PID 创建应用元素；对 Electron/Chromium 会显式打开 `AXManualAccessibility` / `AXEnhancedUserInterface` 并等待辅助功能树构建。
- 只有 `errNoFocusedElement` 不兜底；空选区、元素失效、`AXSelectedText` 未暴露等情况退回剪贴板方式（模拟 `Cmd+C`，读完恢复原剪贴板）。
- Windows 没有统一选区接口，直接模拟 `Ctrl+C`：先等修饰键抬起，备份剪贴板，写唯一标记确认复制真的发生，失败重试一次，最后恢复原剪贴板。终端类应用不可用是已知限制。
- Purego 调 C 的注意点：传给 C 的指针要用 `runtime.KeepAlive` 保证存活；`defer cfRelease(focused)` 若在闭包外会在 defer 求值时固定旧指针，重取焦点元素后必须用闭包形式避免 double free。

**请求**（`translate.go`）：

- `translationProviders` 只保留 `Enabled && Configured` 的服务；AI 翻译要求选好 `SupplierID` 和模型，地址/密钥在 `resolvedProviders()` 里从供应商解析。v8→v9 迁移会把旧版直接填写 Base URL/API Key 的 OpenAI 配置自动迁成一个 AI 供应商。
- `translateAll` 并发请求，结果顺序与配置一致，单个失败不影响其他服务，超时 15s。
- 接口地址（`baiduEndpoint`、`googleEndpoint`）是包级变量，测试用 `httptest` 替换。
- `newHTTPClient` 默认 `Proxy = nil`，仅当服务开启「走系统代理」时接入 `netproxy.Proxy`。
- 百度用 MD5 签名；Google 用 Translation Basic 的 API Key；OpenAI 走 Chat Completions，目标语言用英文名写进提示词。

**浮窗**（`translation_window.go`）：

- 单个会话复用，首次划词创建。`startRequests` 递增 `reqID`，旧请求返回时直接丢弃。
- `fitHeight` 手工估算窗口高度（原生 UI 没有内容自适应），内容超出时中间区域 `Scroll` 兜底；高度限制在 240–560。
- 目标语言下拉切换后会重新请求；`Esc` 先关下拉再关窗口；失焦自动隐藏（退出过程中不拦）。
- 提示（权限缺失、无选区、复制成功等）复用浮窗展示，因为此时主窗口可能是隐藏的。

**语言判断**：目标语言为 `auto` 时，原文含汉字且不含假名/谚文 → 英语，否则 → 简体中文。不能只判断汉字，否则日文会被误判成中文。

### 快速启动（`launcher*.go`）

- 启动器是主入口，不可关闭；快捷键默认 `Option+Space`（macOS）/ `Ctrl+Alt+Space`（Windows），`ensureHotkey` 对空值跳过注册，注册失败只 toast，功能中心用状态徽标提示。
- 复用一个置顶浮窗（宽 640，高度 67–540 自适应）：空查询只显示搜索框，有结果时按行数增高，最多 8 行；`desiredHeight` 与 `view` 必须同步改，否则结果行会被裁掉。高度调整走 `fitHeight` 的「立即 / 合并」两路（`planHeight` 决策）：窗口不可见、首次应用、空查询↔展开结果区切换立即生效，输入过程中行数变化合并到停顿 120ms 之后，且 `SetBounds` 只能在 `win.Update` 里执行——在帧构建路径里同步改尺寸会让本帧画出的旧高度位图被 CA 拉伸一帧，看起来就是整窗闪一下。`show` 重置查询、聚焦无边框的 `TextInputBase`；`OnTextKey` 处理 `↑/↓/Enter/Esc`。`ui.TextKey` 只在回调期间有效，**不能保存**。焦点离开输入框后，根视图用 `c.Shortcut(0, ui.KeyEscape)` 兜底关闭。
- 失焦自动隐藏；刚 `Show` 的 150ms 内忽略失焦；因失焦隐藏后的 250ms 内吞掉一次 toggle，避免快捷键先触发失焦、回调又把窗口弹回来。
- Windows 11 会给 `Panel` 圆角窗口描一圈 DWM 边框；UI 若再画 `Border` 就会看到两条平行边框。`hideNativeWindowBorder`（`launcher_border_windows.go`）用 `DWMWA_BORDER_COLOR = DWMWA_COLOR_NONE` 去掉原生描边，创建窗口和 `Show` 后各调用一次。翻译浮窗使用同一处理。
- 应用列表由 `Shell.InstalledApps()` 在后台 goroutine 枚举；应用目录事件合并 1 秒后单独刷新应用列表，距上次成功枚举满 10 分钟后唤起时复查。自动刷新不递增 `gen`。文件索引在首次唤起时后台构建。两者都通过 `win.Update` 回主线程，并用 `gen` 丢弃重建前的旧结果。
- 文件索引（`launcher_index.go`）只扫桌面、下载、文档（深度 4）和主目录浅层（深度 1），跳过隐藏项、系统/缓存/构建目录、`.app` 等包目录和临时文件；符号链接不跟随。总计上限 5000 条、单根 2500 条。
- 真实应用图标通过 `Shell.FileIcon` 加载；它内部会切主线程，所以只能在事件路径（`prefetchIcons`）按当前结果最多 8 个、并发 3 加载。`view()` 只查缓存，绝不能在渲染路径调用 `FileIcon`。
- 搜索评分在 `launcher_search.go`：多词 AND，前缀 > 词首 > 子串；空查询只列应用。搜索源只在功能中心的启动项卡片切换，切换后立即 `persist()`，并通过 `sourcesChanged()` 同步已打开的浮窗。
- **网页搜索**（`websearch.go`）：安装后在商店或功能中心启用，默认关闭。可添加多个搜索引擎，每个配置名称、触发词和含 `%s` 占位符的地址模板；卡片提供百度、Google、Bing 预设和自定义入口。
  - 输入「触发词 + 空格 + 关键词」后结果行是「用某引擎搜索 xxx」，回车用系统默认浏览器打开（macOS `open`、Windows `rundll32`、其他 `xdg-open`）。关键词用 `url.QueryEscape` 编码后填进模板。
  - 触发词必须全局唯一：不能与内置命令、VS Code / Trae / Fork 触发词或另一个搜索引擎重名，冲突时回退并 toast。
  - 只有触发词非空且地址包含 `%s` 的引擎才参与匹配，避免打开没有关键词的地址。
- **VS Code / Trae 快速打开**（`vscode.go`、`trae.go` / `launcher_projects.go`）：安装后在商店或功能中心启用，默认关闭。配置项是触发词（默认 `code` / `trae`）和多个项目文件夹（原生目录多选）。Trae 与 VSCode 同构，探测和启动逻辑各自独立但结构保持一致。
  - 输入「命令 + 空格」进入项目模式；命令部分可以只输入触发词前缀（至少 2 个字符），命中后提示行回车会补全成完整触发词。`projectQuery` 不能先 `TrimSpace`，否则触发空格会被吃掉。只扫描每个配置文件夹的下一级子目录，不递归，跳过隐藏项和符号链接，最多 2000 条。
  - 命令探测在后台串行执行（`vscodeProbeMu` / `traeProbeMu`）：先 `exec.LookPath`，找不到再查平台常见安装位置；找到但不在 PATH 时，在 `~/.toolbox/bin`（Windows）或 `~/.local/bin`（Unix）创建仅供启动器使用的 shim/symlink。**不修改系统 PATH**，也不会自动安装编辑器本体。Trae 的 macOS 路径是 `Trae.app/Contents/Resources/app/bin/trae`。
  - Windows 启动 `.cmd/.bat` 必须经 `cmd.exe /c`，并用 `SysProcAttr{HideWindow:true}` 隐藏控制台（`vscode_run_windows.go`，Trae 复用）。
  - 项目扫描用 `projectGen` 丢弃旧结果；设置变化通过 `vscodeSettingsChanged()` 清空缓存并重扫。探测失败后不要每个按键都重试，`vscode.checked` / `trae.checked` 负责防重。

### 阶段 8 插件权限边界

- 权限只在清单声明：`sdk/permissions.json` 的 34 项，配置型插件不能声明。宿主不校验签名，使用字典内权限不需要宿主改代码，但不得放宽或接受未知权限。
- 宿主没有系统级沙箱，插件是独立进程但以当前用户身份运行。宿主不做插件签名校验（个人自用，只从官方索引和官方 Release 地址下载），权限的约束力只来自安装前展示和打包检查，文档和界面里不得把它描述成系统级隔离。
- `internal/plugin/process.go` 的 `allowEnv` 是插件进程唯一的环境来源，不要为了调试把宿主环境整体透传；插件不能依赖宿主进程的代理或令牌变量。
- 第三方插件仅允许用户通过「自定义插件」手动导入，不接入官方商店。`internal/store` 的 `Verify` 只校验清单、版本、宿主版本、平台和包完整性，不是来源证明，不要把它当成安全校验。
- 正式 `store/index.json` 由插件仓库本地发布脚本或手动工作流通过 `scripts/release_index.py` 合并写入，不要手工覆盖已发布版本。
- 插件改动同步记录在插件仓库 `plugins/<id>/CHANGELOG.md` 的 `## [Unreleased]` 下，共用 SDK、打包与发布工具变更写入插件仓库根日志。发布时自动归档版本和日期，GitHub Release 与商店共享本版说明。商店只在更新弹窗读取索引字段 `releaseNotes`，兼容无此字段的旧索引，不要写入 SDK 清单。
- SDK 文档在 `sdk/README.md`，打包检查在插件仓库 `scripts/check_permissions.py`。调整权限字典时同步修改两处和插件仓库阶段 8 的表格。

### 阶段 7 升级边界

- 2.x 与早期 V3 Dev 都曾使用 v17。生产路径由 `loadVersionedConfig` 在版本改写前识别旧配置。首次升级先写独立备份，再写 v18 和 `pendingPlugins`。不得从开发版自动改写旧版用户目录，不得把配置或备份写入日志。
- `upgrade.go` 仅恢复九项旧工具。插件安装与功能开关分离，已安装项由 `recordRestored` 消除，清空后不能在启动时重新生成。商店操作与恢复互斥，网络和安装在后台运行，主线程只合并结果并保存最新配置。
- 迁移验收使用临时目录。运行 `TOOLBOX_STORE_LIVE=1 go test -race -run TestUpgradePreview .` 需要开发商店候选包。正式版切换、发布和维护分支需另行安排。

### 阶段 6 插件边界

V3 以本节为准。宿主在 `native_tools.go` 转发调用。三个保留 ID 只走已有功能入口，不重复注册通用命令。卸载图片压缩、翻译或截图时都会注销对应入口，宿主不保留任何内置回退。旧压缩算法、翻译窗口和相关测试副本已用 `//go:build ignore` 排除，后续只维护插件仓库的实现。

- 压缩引擎、队列、保存和额度在 `plugins/image-compress`，宿主保留触发词与开关。插件配置文件 `compression.json` 包含明文 TinyPNG Key，禁止写日志或提交。
- 宿主通过匿名管道传递启用且配置完整的翻译服务，禁止把选区、凭据写进命令行、重载参数或日志。翻译窗口关闭后停止状态查询。
- `plugins/screenshot` 同时管理蒙层、贴图、屏幕捕获和屏幕录制权限申请，宿主不再包含这些实现。状态检查必须覆盖活动任务与所有贴图。

### 阶段 5 插件边界

- AI 快问的窗口、第三方网页导航与生命周期在插件仓库 `plugins/ai-chat` 中维护。接受文本参数的原生命令用 `acceptsText` 声明，要求完整触发词，提示补尾随空格。维持原行为，不自动向网页提交文字。
- 配置插件使用 `type: search` 或 `type: project`，只分发 manifest.json，不执行清单内容。只有已安装且已启用的源才参与匹配和探测。配置继续使用现有 Settings，卸载不能清除用户的目录、搜索引擎、开关和自定义触发词。
- 变更来源后刷新启动器、失效项目扫描和异步命令探测。Fork 限 Git 仓库，VS Code 与 Trae 允许普通项目。宿主的三个系统适配器仍负责各平台 CLI 路径、快捷命令及启动逻辑。

### 自定义插件

- 侧栏 `custom` 对所有用户可见。自定义插件与官方商店、开发模式本地商店和目录监听独立。使用数据目录 `custom-plugins` 和独立的安装记录，不参与官方更新或旧版迁移。
- 单平台原生 ZIP 遵循 `sdk.PackageManifest`，原始 ID 保留在清单中，宿主注册时加 `custom-` 前缀。优先保留已有来源的标识，禁止通过自定义插件调用官方专用分发。
- `internal/store/custom.go` 仅提交已检查的本地副本，替换前检查任务状态，通过 active.json 切换。首次安装默认启用，导入与恢复不执行程序。升级、重装、降级后保留配置，启动失败由用户重新导入旧包。
- 变更规范时同步 `sdk/README.md`、`custom_guide.go` 和插件仓库 SDK 副本及示例。官方安装限制不变。

### V3 本地插件

- 仅开发模式（开发版，或 `--dev`/`TOOLBOX_DEV=1` 启动的正式版）监听用户数据目录下的 `dev-plugins`。只放自己信任的本地构建，当前没有原生进程沙箱。临时清单 `<id>.dev.json` 优先于 `<id>.json`。`<id>.disabled` 仅停用本地安装版。
- `plugins.go` 在主线程更新命令表。功能中心、触发词、名称别名、图标及启动器提示统一来自插件清单。文件对比只在插件仓库维护，禁止在宿主保留专用入口。选区数量由 selectionCount 声明。
- 进程通过管道握手并串行交换 JSON，标准错误用于日志。插件仓库的本地开发流程见其 README。修改协议后分别验证宿主、SDK 和插件。

插件商店与本地插件各由 `store.go` 的 `storeView` 管理：`app.storePage` 是线上商店（数据目录 `store/`，`Manager.Local=false`，开发版也允许联网下载），`app.localStorePage` 是开发模式侧栏的「本地插件」（section id `local-store`，数据目录 `local-store/`，`Manager.Local=true` 只读本机插件包，刷新只重读磁盘 `index.json`）。两者索引、安装目录和已安装状态互不共享；`storeItems(view)` 只返回该视图的 catalog 与 installed，不混入其他来源。`cmd/store-preview` 只把本机候选包及其索引复制进本地 `local-store/`（`-app` 可指定宿主目录，默认优先开发版）。开发模式「设置 → 应用行为」卡片有「本地调试」开关（`Settings.LocalDebug`，`app.setLocalDebug`，仅 `devMode` 显示）：开启后 `visibleSections()` 只给「本地插件」入口、启动 `dev-plugins` 监听（`startDevWatch`）并加载 `local-store/` 安装；关闭后只给「插件商店」入口，`stopDevWatch()` 停止监听并清空 `devManifests`，清空 `localStorePage.installed` 并 `syncPlugins()`，本地安装与热重载插件都不参与合并。`syncPlugins()` 只在 `devMode && Settings.LocalDebug` 时读取 `devManifests` 与 `localStorePage`。开发模式本地页顶部只读展示 `dev-plugins` 热重载中的插件（`app.devManifests`），不提供安装/卸载按钮。`syncPlugins()` 合并优先级为 `dev-plugins` > `local-store` 已安装 > `store` 已安装，同 ID 只注册一份，卸载本地后自动回落线上；`dev-plugins` 进程为 `TOOLBOX_PLUGIN_MODE=dev`，`local-store` 与 `store` 安装为 store 模式。全局操作锁 `app.storeBusy`（插件 ID 或 `upgradeBusy`）同时作用于两个页面、`openPlugin` 和 `native_tools.go`，锁定时禁用安装/卸载/刷新/重试按钮；`resumeUpgrade` 与 `PendingPlugins` 只操作线上 manager。安装前由 `internal/store` 校验清单、平台、兼容性和完整性（不做签名校验）；商店版按 `installed/<id>/<version>` 隔离，`active.json` 原子切换；网络索引从官方 GitHub 仓库拉取，不做签名校验。商店卡片只负责安装、更新、卸载，不显示启用开关，筛选为全部/分类/已安装，与功能中心共享 SDK 分类及顺序，空分类隐藏。插件启用在功能中心每一行用 `featureSwitch` 控制：`translate`、`screenshot`、`image-compress`、`vscode`、`trae`、`fork`、`web-search` 走各自 Settings 字段（`pluginSwitch`），其余插件读写 `Settings.PluginEnabled`（`pluginEnabled`/`setPluginEnabled`，缺省启用、停用时记录 false）；停用的插件命令在 `builtinCommand.enabled`、`matchBuiltinCommand`、`lookupBuiltinCommand` 和启动器提示里被跳过。插件自带的触发词和快捷键可在功能中心齿轮弹框里修改：通用插件行（`plugin-<id>`）的弹框由 `pluginSettingsBody` 渲染触发词（`Settings.PluginKeywords`）与快捷键，`translate`/`screenshot`/`image-compress` 以及 `web-search`/`vscode`/`trae`/`fork` 弹框也都提供快捷键录制；覆盖值经 `setPluginKeyword` 写入后 `syncPlugins()` 重建命令表，`setHotkey`/`pluginHotkey` 读写 `PluginHotkeys`（空字符串表示清除清单自带的默认快捷键），清单可选字段 `hotkey` 作为默认全局快捷键。`registerHotkeys()` 为每个已启用插件注册 `plugin-<id>` 槽位并用 `triggerPlugin` 触发，`findHotkeyConflict` 覆盖所有插件槽位。

### 内置命令（`launcher_commands.go`）

- `builtinCommandTable()` 是唯一声明处，搜索匹配（`matchBuiltinCommand`）、结果行渲染、`activate` 分发、功能中心的内置命令折叠小节都只读这张表，新增命令不要再加第六处 switch。
- 截图、翻译不是内置命令，只走快捷键/托盘；功能模块的开关也不再影响命令匹配。
- `Run` 返回 error 时写入 `s.notice`。
- `enabled(a)` 是命令可用性的纯函数，结果生成、执行兜底和功能中心命令说明共用；图片压缩开关关闭时隐藏并停用 `tiny`，不能用旧的选中结果绕过。
- 命令触发词一律前缀匹配（至少 2 个 rune，完全相等优先），与网页搜索/项目触发词同一套规则：`rei`/`重建` 命中重建索引，`ti` 命中图片压缩；不再做子串匹配，否则 `tin` 会被 `settings` 里的片段抢走。少于 2 个 rune 不提示；`isBuiltinCommand` 只做精确匹配，供网页搜索/项目触发词的冲突校验用。
- 结果行 `path` 用 `"cmd-"+id` 作为稳定 UI key，重复会导致输入/选中状态串行。
- `KeepOpen` 的命令（重建索引）跑完保留浮窗，其余命令执行后关闭浮窗。
- 主窗口可能常驻隐藏，提示统一走 `a.notify(msg)`：启动器可见就写 `s.notice`，否则才 `a.toast`。

### 图片压缩（`image_compress*.go`）

- 启动器 `tiny` 调 `showImageCompressor()`，功能中心的图片压缩卡片提供独立开关与打开入口，关闭时隐藏窗口并同步移除命令；单例窗口关闭只隐藏。原生多选对话框和 `DroppedFiles()` 共用 `addPaths`，按绝对路径去重，只接受 PNG / JPEG / WebP；添加后只进入等待队列，不自动压缩或上传，由「开始压缩」/单项「压缩」显式启动。
- 调度由 `pump` 统一驱动：`startAll` 把 `batch` 置 true 后按引擎并发度补位（队列里有等待项时只压等待项；一张等待的都没有时，把已完成/失败的图片重置为等待再重压，供切引擎或改参数后重来），云端并发张数取配置 `CloudConcurrency`（`cloudConcurrency()` 夹到 1–6，零值按 `defaultCloudConcurrency`=3），本地压缩是纯 CPU 仍串行；`startOne` 只处理当前项，单项失败不阻塞其他图片。批次是否结束看 `inflight`（在飞数量），不能再用单个 `running` 布尔量。后台读取/压缩后用 `dispatch`（内部 `win.Update`）回主线程，并用条目 ID + `Generation` 丢弃重试前的旧结果；`main.go` 退出时取消 session context。测试里没有窗口，`dispatch` 把回调入队，由 `drainDispatch` 在测试协程执行，保持队列状态只被串行修改。
- 本地引擎：PNG/JPEG 用标准库，WebP 用 CGo-free 的 `github.com/gen2brain/webp`（libwebp WASM 转纯 Go），缩放用 `golang.org/x/image/draw`。保留原格式，最长边只缩小不放大；未缩放且编码结果更大时保留原字节。
- PNG 多一条索引色路径（`pngPalettedImage`）：颜色数 ≤256 时按原始 `At()` 颜色值建调色板编成 8 位索引色，与真彩色那份取更小者，像素完全一致——界面切图和图标这类平色图靠它才能压动，光靠标准库重新编码往往比原图还大。
- 颜色数超过 256 时走有损量化（`image_compress_quantize.go` 的 `pngQuantizedImage`，受 `PNGLossy` 控制，默认开）：直方图按**预乘 RGBA** 打包统计（透明像素自然汇聚成一档，否则量化后透明区会变成不透明黑），再按「最宽通道范围 × 像素数」做中位切分到 256 档，调色板取各档加权平均，像素按唯一色缓存就近匹配。这条路径对应 quick-upload-image 里 libimagequant 的角色（Go 没有 CGo-free 的 imagequant，`github.com/xyproto/palgen`、`github.com/soniakeys/quant/median` 都会在 `color.RGBAModel` 换算里把 alpha 抹平，实测毁掉透明背景）。索引色那份固定用 `png.BestCompression` 编码：数据只有 1 字节/像素，最高级别实测只要几毫秒，沿用低级别会白亏约 15% 体积。
- 选定级别没压小时，PNG 会再试一次最高级别（仅 `PNGLevel < 5`），因为用户的预期是「变小」而不是「按我选的级别变小」。真压不动时保留原字节，卡片文案是「已是最小，未再压缩」，不要再显示「减少 0%」。
- TinyPNG 上传 `POST https://api.tinify.com/shrink` 后下载 output URL；401/429 轮换 Key，记录 Compression-Count；当月用量以响应头 `Compression-Count` 为准（TinyPNG 对压不动的图、8 小时内重复上传的同一张图都不计费，所以「压 14 张只涨 3 次」是正常的），由 `bumpTinyPNGUsage` 做「不后退取最大 + `UsageMonth` 跨月清零」——并发压缩时这个头会乱序返回，直接覆盖会被旧值拉回去。最长边通过 TinyPNG resize transform 实现。`tinyPNGEndpoint` 是包级变量，测试用 `httptest`，不在测试里请求真实服务。
- 额度刷新（`probeUsage`）：TinyPNG 没有查额度的接口，只能上传一张内嵌的 70 字节 1×1 PNG（`tinyPNGProbePNGBase64`，不新增资源文件）再读响应头 `Compression-Count`。实测服务端对它压不动、不计费，所以这是零成本探测；只读响应头，绝不解析 `output.url`，更不下载压缩结果。头缺失或非法必须报错，**不能当 0 处理**，否则跨月时会把用量清零。
- 刷新时机不做定时器：`refreshQuotaIfDue()` 只挂在窗口 `OnShow`（MyGo 只在不可见→可见时触发）、切到云端引擎、保存新 Key 这三个「窗口打开」语义的入口，由 `quotaRefreshDue()` 判断距 `QuotaRefreshedAt` 是否超过 `QuotaRefreshHours`（默认 6，0 关闭）。`QuotaRefreshedAt` 要落盘，重启后仍然遵守间隔；探测成功才写，失败只提示一次不重试，否则一次网络故障会把间隔白挡几个小时。结果经 `applyProbedUsage` 按「本次实际使用的 Key」字符串匹配后写入，对不上就丢弃（探测期间用户可能换了 Key）；换 Key 时把 `QuotaRefreshedAt` 清零。没有窗口的会话（测试构造的）一律不探测，测试不可能联网。
- 「下载」在原图旁生成 `-tiny` 文件并重名追加序号；「覆盖原图」必须确认，校验结果可解码且格式一致后，以同目录临时文件 + 备份回滚替换，保留权限。ZIP 只含勾选且已完成的项，去除目录并处理重名。
- 设置即时保存；TinyPNG 只维护一把 API Key（界面显示脱敏值、可替换或移除），但配置仍是明文。压缩设置在独立弹框中：本地模式是 0–6 的 PNG 优化级别、JPEG/WebP 质量和最长边像素四格，外加「PNG 有损量化（256 色）」勾选框（默认开），云端模式显示这一把 Key、「同时压缩张数（1–6）」（默认 3）和「额度刷新间隔（小时，0 关闭）」（默认 6，最长边等本地参数不展示）。标题栏的引擎切换是「TinyPNG 云」在前、「本地压缩」在后，云端模式且配了 Key 时左边显示 `本月剩余 N 次`（本地模式不显示）（`tinyPNGQuota` 用免费额度 500 减掉账本里记的当月用量推算，用完了显示「本月额度已用完」）。图片压缩窗口固定 1000×760，使用浅色卡片工作台：没有独立拖放面板，整块「压缩队列」面板本身就是拖放区（`panel.DroppedFiles()` / `panel.FileDragOver()`，拖入时描边高亮），标题栏右侧依次是打包下载选中、清空队列、一键覆盖、选择图片、开始压缩；队列里是一行两列的压缩卡片（卡片内缩略图、文案和图标按钮同排，按钮文字只放在 Tooltip 里；缩略图在 `loadThumbnails` 里后台缩放成 96 像素位图，不能直接把原图交给 `ui.DecodeBitmap`）；文件对话框/确认/保存走 MyGo 原生 Dialog。

### 快捷键

- 默认值按平台区分（`model.go`）：启动器 macOS `Alt+Space`、其他平台 `Ctrl+Alt+Space`；翻译 macOS `Alt+D`、其他 `Ctrl+Alt+D`；截图 macOS `F1`、其他 `Ctrl+Alt+S`。
- 录制（`hotkey.go`）：把物理键转成 accelerator，普通键必须带修饰键，功能键可单独使用。**录制前必须先注销所有全局快捷键**，否则按当前组合键会被全局注册截走；录制结束恢复注册并立即落盘。
- 任意两个插件使用相同组合键时给冲突提示（`findHotkeyConflict` 忽略空值）；注册失败会 toast，不再静默失效。
- 托盘菜单的 accelerator 在右键弹出前刷新，录制后无需重启。

### 平台适配与资源

- 平台差异全部用构建标签：`selection_*`、`window_level_*`。Linux 目前没有选区读取实现；截图相关的平台代码在插件仓库 `plugins/screenshot`。
- macOS 覆盖层层级/样式、键盘焦点通过 Objective-C runtime 调整（`window_level_darwin.go`）。
- 窗口枚举与悬停选窗（`capture_hover_*.go`）已随截图实现迁到插件仓库 `plugins/screenshot`；宿主 `selection_darwin.go` 只保留选区读取所需的 Accessibility 绑定（先 `loadAX()`）。
- 图标：`resources/icon.png` 用 `go:embed` 嵌入；线性图标和品牌图标是 SVG 字符串表，初始化时 `ui.MustParseSVG` 解析一次，避免每帧重复解析。
- 应用版本唯一来源是 `mygo.json` 的 `version`；`appVersion()` 优先读打包信息，开发构建回退到内嵌的 `mygo.json`。

## 测试

- UI 测试用 `ui.NewTester(view, w, h)`，可 `HasText`、`Click`、模拟输入/快捷键并多次 `Frame()`。断言依赖系统中文字体，所以 CI 的 test job 固定在 `macos-latest`。
- 截图相关测试（`capture_hover_test.go`、`marks_test.go`、`pin_test.go` 等）已随实现迁到插件仓库 `plugins/screenshot`；宿主用 `TestNativeToolRegistration` 等覆盖截图入口的注册与移除。
- `render_test.go` 只在 `RENDER=1` 时运行，把功能中心（含翻译/截图/启动项展开态）、启动器快捷键弹窗、AI供应商、设置页、启动器浮窗和图片压缩窗口渲染成 PNG 到系统临时目录的 `toolbox_render`，用于人工核对布局，不参与 CI。
- 翻译测试用 `httptest`，不访问真实接口；覆盖语言判断、Provider 过滤、百度错误码等。
- 启动器测试分四层：`launcher_search_test.go` 覆盖评分/过滤/排序；`launcher_index_test.go` 用临时目录验证跳过规则、深度和上限；`launcher_projects_test.go` 覆盖「命令 + 空格」解析、下一级目录扫描和项目过滤；`launcher_test.go` 用 `ui.NewTester` 渲染浮窗，并注入假应用/文件/项目和 `launchApp`/`openPath`/`launchProject`，不启动真实应用。
- `vscode_test.go` / `trae_test.go` 覆盖未知命令探测、shim 不覆盖已有文件、Windows 安装路径、缺失项目目录和项目模式；不会真的启动编辑器。
- `websearch_test.go` 覆盖 URL 编码、触发词解析与补全、冲突校验、预设增删和占位符校验；打开浏览器通过注入函数断言，不会真的启动浏览器。
- `ai_suppliers_test.go` 覆盖模型列表解析、保存校验、编辑/删除和页面渲染；保存测试把 `configPath` 指到临时目录，不写用户配置。
- `image_compress*_test.go` 覆盖三种格式的真实编解码/缩放、无损索引色、有损量化（调色板不超过 256 色且透明区保持透明）、TinyPNG 轮换与缩放转换（httptest）、另存重名、覆盖校验与回滚、ZIP 安全命名和窗口渲染；`tinyRename` 注入覆盖失败，不真实请求云端。额度探测用 `httptest` 断言只发一次 POST、不下载 output（output 故意写成不可达地址）、缺 `Compression-Count` 报错；刷新时机测 `quotaRefreshDue()` 这个纯判断（间隔 0 / 本地模式 / 无 Key / 未到期 / 已过期），不驱动真实网络。
- Windows 专属代码在单独的 `windows-latest` job 运行，macOS 的测试覆盖不到。
- 改动共享状态时加 `-race`；改 UI 行为时优先补 Tester 测试。

## 发版、签名与更新

- 版本流程：改 `mygo.json` 的 `version` + 补 `CHANGELOG.md` 对应小节 → `scripts/release.sh` 检查（工作区干净、tag 不存在、测试通过）→ `--push` 打 `v<version>` tag。workflow 会校验 tag 与版本一致，并用 CHANGELOG 当前小节生成 release 说明。
- CI 构建在 macOS runner 上完成 macOS + Windows 产物，Windows 安装包依赖 `makensis`；更新包需要仓库 secret `MYGO_UPDATER_PRIVATE_KEY`。
- macOS 使用仓库内固定自签名证书（`signing/`，身份 `Toolbox Local Dev`，SHA-1 记录在 `scripts/macos-signing.sh` 和 workflow 中）。目的不是“可信”，而是让 TCC 授权的 designated requirement 从「每次构建都变的 cdhash」变成「bundle id + 证书指纹」，这样升级后屏幕录制/辅助功能授权不会丢。
- `go tool mygo dev` 默认 ad-hoc 签名，开发包每次重建都会丢授权；要复用固定身份用 `scripts/dev.sh`。开发包 bundle id 带 `.dev` 后缀，与正式包是两个独立的 TCC 应用。
- 不要重新生成签名证书：换证书会让所有用户的授权失效。换证书时必须同步更新脚本和 workflow 里的 SHA-1 校验。

## 已知限制

- 翻译凭据和 TinyPNG API Key 明文保存在 `config.json`。
- Linux 没有截图和选区读取实现；Windows 划词在终端类应用不可用，管理员权限运行的应用也可能读不到。
- 截图悬停选窗（插件侧）：候选窗口在抓屏那一刻采样一次，覆盖层打开期间真实窗口移动不会反映（这是刻意的，与冻结画面对齐）。贴图窗口属于本进程会被排除，浮在窗口上时高亮的是它背后的窗口，但输出图里仍包含贴图。Windows 上没有标题且没有 `WS_EX_APPWINDOW` 的窗口不参与命中；跨屏且两屏缩放比例不同的窗口按所在显示器 DPI 近似换算，误差在 1 DIP 级。
- macOS 15 对直接抓屏有约 30 天一次的「Allow For One Month」确认，与签名无关。
- 自签名证书不能公证，新机器首次打开需在「隐私与安全性」里选择「仍要打开」；证书 2036-11-06 到期。
- 原生 UI 没有内容自适应高度，翻译浮窗高度是估算值（`fitHeight`），改布局时要同步调整估算。启动器浮窗按 `launcherHeaderHeight` / `launcherRowHeight` 等常量估算高度（67–540），改行内边距或字号时要同步调整这些常量；结果区仍用 `Scroll` 兜底。
- 快速启动的文件索引只覆盖桌面、下载、文档和主目录浅层，不做全盘搜索、全文搜索或实时监听；索引在首次唤起时建立，应用运行期间不会自动重建（可在「启动器」页或输入 `reindex` 手动重建）。
- 启动器内截图已随内置命令一起移除，截图只走快捷键/托盘，不再需要等待浮窗撤帧。
- VS Code / Trae 快速打开只扫描每个项目根目录的下一级子目录，不递归，也不按 `.git`/`package.json` 判断是否为项目。自动配置的快捷命令位于用户目录（`~/.toolbox/bin` 或 `~/.local/bin`），仅供启动器使用，不改系统 PATH；不会自动安装编辑器本体。
- macOS 的桌面/文档/下载受 TCC 文件访问限制时，索引会跳过无权限目录；浮窗底部和功能中心的启动项卡片会显示提示。

## 开发约定

- 保持改动小而聚焦，沿用现有的即时 UI 写法和命名；新增界面优先复用 `app.go` 里的 `intro`、`iconTile`、`pill`、`primaryBtn`、`secondaryBtn`、`ghostBtn` 等部件。
- 注释解释「为什么」，重点写平台差异、权限/TCC、剪贴板副作用、坐标换算、生命周期陷阱这类从代码看不出的背景。
- 尺寸按 8 点栅格：间距只取 4 / 8 / 16 / 24，按钮和输入框高度统一 32、圆角 8、水平内边距 12（图片压缩窗口用 `tinyGap` / `tinyBtnHeight` / `tinyBtnRadius` / `tinyBtnPadX` 常量）；同一行里的按钮必须同高，不要再写 9 / 13 / 14 这种随手数值，窗口内容优先保证信息密度。
- `README.md` 面向用户，只放功能、下载、权限说明；不要加入本机路径或安装章节。
- 发布推送后不需要盯流水线，用户自己会看构建与 Release 结果。

## 代理协作约定

以下约定从代码里看不出来，但都是本项目实际踩过的坑。

- **规则只写在一处**：新增或调整约定时修改本文件，不要写回 `CLAUDE.md`，也不要另建其他规则文件。
- **文档跟代码一起改**：新增功能、窗口、内置命令、配置字段或迁移步骤时，同步更新本文件对应小节（如「窗口模型」「内置命令」「状态与配置」里的迁移清单）；面向用户的变化在发版时写入 `CHANGELOG.md`。
- **新增配置字段必须配迁移**：在 `migrateConfig` 里新增一级 `schemaVersion` 迁移并递增 `configSchemaVersion`，只给该级之前的配置补默认值。不能统一用 `< configSchemaVersion` 判断，否则会覆盖用户显式关闭的开关。
- **本地运行开发版**：
  - 「打开开发版」默认指用 `bash scripts/dev.sh` 启动热更新模式：保存 Go 代码后自动重建并重启应用，不需要手动重启。它使用固定签名身份，重建后授权不丢；`go tool mygo dev` 默认是 ad-hoc 签名，每次重建都会重置授权。
  - 应用有单实例锁。启动前先退出旧实例（`osascript -e 'quit app "Toolbox V3 Dev"'`），否则新进程只会把旧窗口唤到前台，看到的仍是旧版本。
  - 开发包（bundle id 带 `.dev`）与正式包是两个独立的授权对象，给其中一个授权对另一个不生效。
  - 只有需要验证辅助功能、屏幕录制相关功能时，才改用 `open ".mygo/dev/darwin-arm64/Toolbox V3 Dev.app"` 启动不带热更新的开发包。从终端启动时 macOS 会把这两项授权归属到终端应用，表现为「授权后仍要求授权」。
- **改了可见界面要给用户看实际效果**：热更新进程在运行时，保存代码即自动重建，确认重建成功即可；没有运行时先按上面的方式启动，不要只交付代码和测试结果。
- **提交与推送分开授权**：没有明确要求时不执行 `git commit`、`git push`、打 tag 或发布。「提交代码」只做本地提交，等用户单独说推送再推。
- **提交信息**：遵循 Conventional Commits，用中文，发版相关的提交在末尾用全角括号带版本号，如 `feat: 支持截图自动框选主窗口（2.1.2）`。不添加 `Co-Authored-By`、`Generated with` 等 AI 署名。
- **发版**：先改 `mygo.json` 的 `version` 并补 `CHANGELOG.md`，跑 `scripts/release.sh` 做检查，确认无误后由用户决定是否 `--push`。`signing/` 下的固定签名证书不能重新生成，否则所有用户的系统授权都会失效。
- **如实报告验证范围**：Windows 专属代码在本机只能编译（`GOOS=windows go build ./...`），不能运行；截图、划词翻译等依赖系统权限的功能，在终端启动的实例里无法验证。交付时分开说明哪些实际运行过、哪些只做了静态检查。
