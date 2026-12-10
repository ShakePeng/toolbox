package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

const (
	tinyPending    = "pending"
	tinyProcessing = "processing"
	tinyDone       = "done"
	tinyError      = "error"
)

// 图片压缩是独立工具窗口，沿用参考工具的浅色工作台，而不是功能中心的深色设置页。
var (
	tinyBg         = ui.Hex("#f3f6fa")
	tinySurface    = ui.Hex("#ffffff")
	tinySoft       = ui.Hex("#f8fafc")
	tinyHover      = ui.Hex("#f1f5f9")
	tinyLine       = ui.Hex("#e2e8f0")
	tinyLineStrong = ui.Hex("#cbd5e1")
	tinyText       = ui.Hex("#0f172a")
	tinyTextSoft   = ui.Hex("#475569")
	tinyTextMuted  = ui.Hex("#64748b")
	tinyAccent     = ui.Hex("#0891b2")
	tinyAccentStr  = ui.Hex("#0e7490")
	tinyAccentSoft = ui.Hex("#ecfeff")
	// tinyAccentLine 是淡青描边，只用来框住淡青底的提示条，比正文强调色轻一档，
	// 不要拿它画控件边框，否则和青色文字凑成两套青色。
	tinyAccentLine = ui.Hex("#a5f3fc")
	tinyDanger     = ui.Hex("#dc2626")
	tinySuccess    = ui.Hex("#059669")
)

// 尺寸按 8 点栅格：间距只取 4/8/16/24，按钮高度统一，避免各处随手写
// 9、13 这类数值把窗口撑散、同一行按钮高低不齐。
const (
	tinyGap       = 8
	tinyBtnHeight = 32
	tinyBtnRadius = 8
	tinyBtnPadX   = 12
)

func imageCompressTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = tinyBg
	t.Surface = tinySoft
	t.SurfaceHover = tinyHover
	t.SurfacePressed = tinyLine
	t.Border = tinyLine
	t.Text = tinyText
	t.TextMuted = tinyTextMuted
	t.Accent = tinyAccent
	t.InactiveAccent = tinyAccent
	t.AccentHover = tinyAccentStr
	t.AccentPressed = tinyAccentStr
	t.AccentText = tinySurface
	t.Danger = tinyDanger
	t.Success = tinySuccess
	t.Selection = ui.RGBA(8, 145, 178, 0.22)
	t.Focus = tinyAccent
	t.Radius = 9
	return t
}

// 标题栏和队列里的按钮只有三档配色，几何参数完全一致（高 32、圆角 8、水平内边距 12）：
// 主操作青实底、次要操作白底描边、危险操作只把文字换成红色且同样描边。
// 混进无描边的 ghost 样式或第四种颜色，一行按钮就会看起来各属于不同控件。
func tinyPrimaryBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(tinyAccent).TextColor(tinySurface).Bold().
		MinHeight(tinyBtnHeight).Radius(tinyBtnRadius).Padding(0, tinyBtnPadX)
}

func tinySecondaryBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(tinySurface).TextColor(tinyTextSoft).
		Border(1, tinyLine).MinHeight(tinyBtnHeight).Radius(tinyBtnRadius).Padding(0, tinyBtnPadX)
}

// tinyDangerBtn 是「清空队列」这类不可撤销的次要操作：形状和次要按钮一致，
// 只把文字和描边换成危险色，避免在白色面板上出现一枝没有边界的红字。
func tinyDangerBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(tinySurface).TextColor(tinyDanger).
		Border(1, tinyLineStrong).MinHeight(tinyBtnHeight).Radius(tinyBtnRadius).Padding(0, tinyBtnPadX)
}

// tinyGhostBtn 与另两个按钮同高同内边距，只是没有底色和描边，
// 只用在设置弹框里「移除 Key」这种行内文字动作；标题栏里不要用。
func tinyGhostBtn(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Background(ui.Transparent).TextColor(tinyTextMuted).
		MinHeight(tinyBtnHeight).Radius(tinyBtnRadius).Padding(0, tinyBtnPadX)
}

type imageCompressItem struct {
	ID           int
	SourcePath   string
	Format       string
	OriginalSize int64
	Data         []byte
	Width        int
	Height       int
	Thumb        *ui.Bitmap
	Status       string
	Err          string
	Selected     bool
	Saving       bool
	Generation   int
}

// imageCompressSession 只从主线程修改队列；后台任务拿到的是设置和路径快照，
// 返回时必须匹配 ID 与 Generation，避免重试/移除后的旧结果污染新任务。
type imageCompressSession struct {
	app     *app
	win     *mygo.Window
	ctx     context.Context
	cancel  context.CancelFunc
	items   []*imageCompressItem
	nextID  int
	running bool
	notice  string
	zipping bool
	// inflight 是当前在飞的任务数，batch 表示正在跑批量队列。
	// 云端压缩走并发（最多 tinyCloudConcurrency 张），所以要按这两个字段
	// 判断批次是否结束，不能用单个布尔量。
	inflight int
	batch    bool
	// onIdle 只在批次跑完时回调一次，测试用它等批量结束。
	onIdle        func()
	dispatchMu    sync.Mutex
	dispatchQueue []func()
	// overwriting 表示正在批量覆盖原图，期间禁止再次触发和重复标记。
	overwriting bool

	// settingsOpen 控制压缩设置弹框；设置不再占一整页，避免在工具页和设置页之间来回切换。
	settingsOpen bool

	jpegQualityText  string
	webpQualityText  string
	pngLevelText     string
	maxEdgeText      string
	concurrencyText  string
	quotaRefreshText string
	newKey           string

	// quotaProbing 表示额度探测在飞，用来避免连续开关窗口时发两次请求。
	// 不做定时器：只在窗口打开、切换引擎、换 Key 时按间隔检查一次。
	quotaProbing bool
	// quotaInterval 只给测试注入，非零时覆盖配置里的小时数。
	quotaInterval time.Duration
}

func (a *app) showImageCompressor() {
	if !a.settings.ImageCompress.Enabled {
		a.notify("图片压缩未开启，请先在功能中心打开")
		return
	}
	if a.compressor != nil {
		a.compressor.win.Show()
		a.compressor.win.Focus()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &imageCompressSession{app: a, ctx: ctx, cancel: cancel}
	s.syncSettingDrafts()
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         "图片压缩",
		Width:         1000,
		Height:        760,
		DisableResize: true,
		Content:       ui.View(s.view),
	})
	s.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		s.win.Hide()
	})
	// 额度刷新只挂在「窗口变成可见」这一下：OnShow 只在不可见→可见时触发，
	// 反复 Show 已打开的窗口不会重复请求。距上次刷新没超过设定间隔时这里什么都不做。
	s.win.OnShow(func() { s.refreshQuotaIfDue() })
	a.compressor = s
	s.win.Show()
	s.win.Focus()
}

// afterImageCompressToggle 同步启动器命令；关闭时连已打开的窗口一起收起。
func (a *app) afterImageCompressToggle() {
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	if !a.settings.ImageCompress.Enabled && a.compressor != nil {
		a.compressor.win.Hide()
	}
	if a.launcher != nil {
		a.launcher.sourcesChanged()
	}
	if a.settings.ImageCompress.Enabled {
		a.toast("图片压缩已开启")
	} else {
		a.toast("图片压缩已关闭，触发词已停用")
	}
}

// afterImageCompressCommandChange 在功能中心外层卡片上改触发词后保存，
// 并让已打开的启动器浮窗重新匹配新触发词。
func (a *app) afterImageCompressCommandChange() {
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	if a.launcher != nil {
		a.launcher.sourcesChanged()
	}
}

func (s *imageCompressSession) syncSettingDrafts() {
	opts := compressOptionsFromSettings(s.app.settings.ImageCompress)
	s.jpegQualityText = strconv.Itoa(opts.JPEGQuality)
	s.webpQualityText = strconv.Itoa(opts.WebPQuality)
	s.pngLevelText = strconv.Itoa(opts.PNGLevel)
	// 0 表示不限制，直接显示 0 比留空更好理解。
	s.maxEdgeText = strconv.Itoa(opts.MaxEdge)
	s.concurrencyText = strconv.Itoa(cloudConcurrency(s.app.settings.ImageCompress))
	// 0 是「关闭自动刷新」，原样显示；只有越界值才回落默认，免得输入框出现负数。
	hours := s.app.settings.ImageCompress.QuotaRefreshHours
	if hours < 0 || hours > maxQuotaRefreshHours {
		hours = defaultQuotaRefreshHours
	}
	s.quotaRefreshText = strconv.Itoa(hours)
}

// cloudConcurrency 把配置里的并发张数夹到合法区间，零值（老配置）按默认值处理。
func cloudConcurrency(cfg ImageCompressSettings) int {
	value := cfg.CloudConcurrency
	if value <= 0 {
		value = defaultCloudConcurrency
	}
	return min(max(value, minCloudConcurrency), maxCloudConcurrency)
}

func (s *imageCompressSession) chooseImages() {
	win := s.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: "选择要压缩的图片", Multiple: true,
			Filters: []mygo.FileFilter{{Name: "PNG / JPEG / WebP", Extensions: []string{"png", "jpg", "jpeg", "webp"}}},
		})
		win.Update(func() {
			if err != nil {
				s.notice = "选择图片失败：" + err.Error()
				return
			}
			s.addPaths(paths)
		})
	}()
}

// addPaths 同时服务文件对话框和拖放，保证两种入口使用同一套去重与格式检查。
func (s *imageCompressSession) addPaths(paths []string) {
	added, rejected := 0, 0
	var addedItems []*imageCompressItem
	existing := make(map[string]bool, len(s.items))
	for _, item := range s.items {
		existing[item.SourcePath] = true
	}
	for _, name := range paths {
		format, err := imageFormatForPath(name)
		if err != nil {
			rejected++
			continue
		}
		absolute, err := filepath.Abs(name)
		if err != nil {
			rejected++
			continue
		}
		absolute = filepath.Clean(absolute)
		if existing[absolute] {
			continue
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.Mode().IsRegular() {
			rejected++
			continue
		}
		s.nextID++
		item := &imageCompressItem{
			ID: s.nextID, SourcePath: absolute, Format: format, OriginalSize: info.Size(),
			Status: tinyPending, Selected: true,
		}
		s.items = append(s.items, item)
		addedItems = append(addedItems, item)
		existing[absolute] = true
		added++
	}
	// 缩略图后台补；队列行先以文件名占位，避免选完图后一段空白等待。
	go s.loadThumbnails(addedItems)
	if rejected > 0 {
		s.notice = fmt.Sprintf("已添加 %d 张，跳过 %d 个不支持或不可读的文件", added, rejected)
	} else if added > 0 {
		s.notice = ""
	}
	// 选图只进入待压缩队列，由用户点击「开始压缩」；避免文件对话框一关闭就上传云端。
}

// startAll 只处理点击时已等待的图片；队列里一张等待的都没有时，把已完成和失败的
// 图片整体重压一遍——换引擎、改完参数后不满意，不用重新选图再点一次。
// 处理过程中新加入的图片会接着当前批次执行。
func (s *imageCompressSession) startAll() {
	if s.running {
		s.notice = "正在压缩，请等待当前批次完成"
		return
	}
	pending := 0
	for _, item := range s.items {
		if item.Status == tinyPending {
			pending++
		}
	}
	if pending == 0 {
		for _, item := range s.items {
			if item.Status != tinyDone && item.Status != tinyError {
				continue
			}
			// 上一次的结果和缩略图都要清掉：重压期间沿用旧图会让人以为已经生效。
			item.Status, item.Err = tinyPending, ""
			item.Data, item.Thumb = nil, nil
			pending++
		}
		if pending > 0 {
			s.notice = fmt.Sprintf("正在重新压缩 %d 张", pending)
		}
	}
	if pending == 0 {
		s.notice = "请先选择图片，或添加需要重新压缩的图片"
		return
	}
	if s.cloudEngine() && !hasTinyPNGKey(s.app.settings.ImageCompress.TinyPNGKeys) {
		// 批量开始时一次性标记所有等待项，不为每张图重复发起必然失败的请求。
		for _, item := range s.items {
			if item.Status == tinyPending {
				item.Status = tinyError
				item.Err = "请先在压缩设置中添加 TinyPNG API Key"
			}
		}
		s.notice = "TinyPNG 云需要先配置 API Key"
		return
	}
	s.notice = ""
	s.batch = true
	s.pump()
}

// startOne 服务队列行的「压缩」按钮，只启动这一张，不连带执行其他等待项。
func (s *imageCompressSession) startOne(id int) {
	if s.running {
		s.notice = "正在压缩其他图片，请稍候"
		return
	}
	item := s.item(id)
	if item == nil || (item.Status != tinyPending && item.Status != tinyError) {
		return
	}
	if s.cloudEngine() && !hasTinyPNGKey(s.app.settings.ImageCompress.TinyPNGKeys) {
		item.Status, item.Err = tinyError, "请先在压缩设置中添加 TinyPNG API Key"
		s.notice = "TinyPNG 云需要先配置 API Key"
		return
	}
	item.Status, item.Err = tinyPending, ""
	item.Generation++
	s.notice = ""
	s.processItem(item)
}

func (s *imageCompressSession) cloudEngine() bool {
	return s.app.settings.ImageCompress.Engine == "tinypng"
}

// pump 按引擎决定并发度：云端压缩的耗时几乎全花在上传和下载的等待上，
// 串行会让批量耗时随张数线性增长；本地压缩是纯 CPU，并发只会和界面抢核，
// 保持串行。等待项按队列顺序补位，在飞的请求返回一个就补一个。
func (s *imageCompressSession) pump() {
	if s.ctx.Err() != nil {
		s.batch, s.running = false, false
		return
	}
	limit := 1
	if s.cloudEngine() {
		limit = cloudConcurrency(s.app.settings.ImageCompress)
	}
	for s.inflight < limit {
		next := s.nextPending()
		if next == nil {
			break
		}
		s.processItem(next)
	}
	if s.inflight == 0 {
		s.batch, s.running = false, false
		if s.onIdle != nil {
			s.onIdle()
		}
	}
}

func (s *imageCompressSession) nextPending() *imageCompressItem {
	for _, item := range s.items {
		if item.Status == tinyPending {
			return item
		}
	}
	return nil
}

func (s *imageCompressSession) processItem(next *imageCompressItem) {
	settings := s.app.settings.ImageCompress
	next.Status = tinyProcessing
	next.Err = ""
	next.Generation++
	s.running = true
	s.inflight++
	id, generation := next.ID, next.Generation
	source, format := next.SourcePath, next.Format
	opts := compressOptionsFromSettings(settings)
	keys := append([]TinyPNGKey(nil), settings.TinyPNGKeys...)

	go func() {
		input, err := os.ReadFile(source)
		var result imageCompressResult
		if err == nil {
			result, err = newCompressEngine(settings.Engine, keys).Compress(s.ctx, input, format, opts)
		} else {
			err = fmt.Errorf("读取文件失败：%w", err)
		}
		var thumb *ui.Bitmap
		if err == nil {
			thumb, err = thumbnailFromBytes(result.Data, format)
		}
		s.dispatch(func() {
			if item := s.item(id); item != nil && item.Generation == generation {
				if err != nil {
					item.Status, item.Err = tinyError, err.Error()
					item.Data, item.Thumb = nil, nil
				} else {
					item.Status = tinyDone
					item.Data, item.Thumb = result.Data, thumb
					item.Width, item.Height = result.Width, result.Height
					if result.KeyIndex >= 0 && result.KeyIndex < len(s.app.settings.ImageCompress.TinyPNGKeys) {
						key := &s.app.settings.ImageCompress.TinyPNGKeys[result.KeyIndex]
						bumpTinyPNGUsage(key, result.Usage, time.Now())
						_ = s.app.persist()
					}
				}
			}
			s.inflight--
			if s.batch {
				s.pump()
			} else if s.inflight == 0 {
				s.running = false
			}
		})
	}()
}

// newCompressEngine 是包级变量，测试可以换成假引擎，不真的上传或编码。
var newCompressEngine = func(engine string, keys []TinyPNGKey) imageCompressEngine {
	if engine == "tinypng" {
		return newTinyPNGCompressor(nil, keys)
	}
	return localImageCompressor{}
}

// dispatch 把后台结果交回主线程。测试没有窗口，回调先入队，由 drainDispatch
// 在测试协程里按顺序执行，和真实主线程一样保证队列状态只被串行修改。
func (s *imageCompressSession) dispatch(fn func()) {
	if s.win == nil {
		s.dispatchMu.Lock()
		s.dispatchQueue = append(s.dispatchQueue, fn)
		s.dispatchMu.Unlock()
		return
	}
	s.win.Update(fn)
}

func (s *imageCompressSession) drainDispatch() {
	for {
		s.dispatchMu.Lock()
		if len(s.dispatchQueue) == 0 {
			s.dispatchMu.Unlock()
			return
		}
		fn := s.dispatchQueue[0]
		s.dispatchQueue = s.dispatchQueue[1:]
		s.dispatchMu.Unlock()
		fn()
	}
}

func hasTinyPNGKey(keys []TinyPNGKey) bool {
	for _, item := range keys {
		if strings.TrimSpace(item.Key) != "" {
			return true
		}
	}
	return false
}

// probeTinyPNGUsage 是包级变量，测试换成假实现，不真的上传探针。
var probeTinyPNGUsage = func(ctx context.Context, keys []TinyPNGKey) (int, string, error) {
	return newTinyPNGCompressor(nil, keys).probeUsage(ctx)
}

// quotaRefreshInterval 返回额度刷新间隔，0 表示关闭（用户把小时数填成 0）。
func (s *imageCompressSession) quotaRefreshInterval() time.Duration {
	if s.quotaInterval > 0 { // 测试注入
		return s.quotaInterval
	}
	hours := s.app.settings.ImageCompress.QuotaRefreshHours
	if hours <= 0 {
		return 0
	}
	return time.Duration(hours) * time.Hour
}

// quotaRefreshDue 是纯判断：间隔是否已过、是不是云模式、有没有 Key。
// 单独拆出来是因为定时判断最容易出错（0 表示关闭、上次刷新时间要落盘），
// 这样可以不联网地测。
func (s *imageCompressSession) quotaRefreshDue(now time.Time) bool {
	interval := s.quotaRefreshInterval()
	if interval <= 0 {
		return false
	}
	cfg := s.app.settings.ImageCompress
	if cfg.Engine != "tinypng" || !hasTinyPNGKey(cfg.TinyPNGKeys) {
		return false
	}
	// 从没刷新过（0）算到期；否则等间隔走完再刷，避免反复开关窗口都发请求。
	if cfg.QuotaRefreshedAt <= 0 {
		return true
	}
	return now.Sub(time.Unix(cfg.QuotaRefreshedAt, 0)) >= interval
}

// refreshQuotaIfDue 在窗口打开时检查一次额度：距上次成功刷新还没到间隔就直接返回，
// 所以反复开关窗口不会每次都请求。探测本身是上传一张压不动的 1×1 PNG，
// 服务端不计费，也不需要下载结果。
func (s *imageCompressSession) refreshQuotaIfDue() {
	// 没有窗口的会话只存在于测试里：不探测，测试也就不可能真的联网。
	if s.win == nil || s.quotaProbing || !s.quotaRefreshDue(time.Now()) {
		return
	}
	cfg := s.app.settings.ImageCompress
	if s.ctx != nil && s.ctx.Err() != nil {
		return
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	keys := append([]TinyPNGKey(nil), cfg.TinyPNGKeys...)
	s.quotaProbing = true
	go func() {
		usage, key, err := probeTinyPNGUsage(ctx, keys)
		s.dispatch(func() {
			s.quotaProbing = false
			if err != nil {
				// 失败不写刷新时间，下次打开窗口还会再试；提示一声就够，不重试。
				if s.notice == "" && ctx.Err() == nil {
					s.notice = "额度刷新失败：" + err.Error()
				}
				return
			}
			s.applyProbedUsage(key, usage, time.Now())
		})
	}()
}

// applyProbedUsage 把探测结果写进当前 Key。探测期间用户可能换了 Key，
// 对不上就直接丢弃，免得把旧账号的计数写进新 Key。
func (s *imageCompressSession) applyProbedUsage(key string, usage int, now time.Time) {
	cfg := &s.app.settings.ImageCompress
	for i := range cfg.TinyPNGKeys {
		if strings.TrimSpace(cfg.TinyPNGKeys[i].Key) != key {
			continue
		}
		// 探测是权威值：直接覆盖，才能纠正历史上多记的数字（压缩响应之间才需要取最大）。
		setTinyPNGUsage(&cfg.TinyPNGKeys[i], usage, now)
		cfg.QuotaRefreshedAt = now.Unix()
		_ = s.app.persist()
		return
	}
}

func (s *imageCompressSession) item(id int) *imageCompressItem {
	for _, item := range s.items {
		if item.ID == id {
			return item
		}
	}
	return nil
}

func (s *imageCompressSession) retry(id int) {
	s.startOne(id)
}

func (s *imageCompressSession) remove(id int) {
	for i, item := range s.items {
		if item.ID == id {
			item.Generation++
			s.items = append(s.items[:i], s.items[i+1:]...)
			return
		}
	}
}

func (s *imageCompressSession) clearQueue() {
	if s.running {
		s.notice = "当前图片压缩完成后才能清空队列"
		return
	}
	for _, item := range s.items {
		item.Generation++
	}
	s.items = nil
	s.notice = ""
}

func (s *imageCompressSession) download(id int, overwrite bool) {
	item := s.item(id)
	if item == nil || item.Status != tinyDone || item.Saving {
		return
	}
	item.Saving = true
	source, format := item.SourcePath, item.Format
	data := append([]byte(nil), item.Data...)
	win := s.win
	go func() {
		if overwrite {
			choice, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent: win, Type: mygo.MessageWarning, Title: "覆盖原图",
				Message: "确定用压缩结果覆盖原图吗？", Detail: filepath.Base(source) + "\n此操作会替换原文件。",
				Buttons: []string{"取消", "覆盖原图"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
			})
			if err != nil || choice.Button != 1 {
				win.Update(func() {
					if current := s.item(id); current != nil {
						current.Saving = false
					}
					if err != nil {
						s.notice = "覆盖确认失败：" + err.Error()
					}
				})
				return
			}
			err = overwriteTinyOriginal(source, format, data)
			win.Update(func() {
				if current := s.item(id); current != nil {
					current.Saving = false
					if err == nil {
						current.OriginalSize = int64(len(data))
					}
				}
				if err != nil {
					s.notice = "覆盖失败：" + err.Error()
				} else {
					s.notice = "已覆盖原图：" + filepath.Base(source)
				}
			})
			return
		}
		output, err := saveTinyBeside(source, data)
		win.Update(func() {
			if current := s.item(id); current != nil {
				current.Saving = false
			}
			if err != nil {
				s.notice = "保存失败：" + err.Error()
			} else {
				s.notice = "已保存：" + output
			}
		})
	}()
}

// overwriteAll 一键把已完成的压缩结果覆盖回原图：只确认一次，
// 之后逐张串行覆盖，单张失败不阻塞其他图片。
func (s *imageCompressSession) overwriteAll() {
	if s.overwriting || s.running {
		return
	}
	var targets []*imageCompressItem
	for _, item := range s.items {
		if item.Status == tinyDone && !item.Saving {
			targets = append(targets, item)
		}
	}
	if len(targets) == 0 {
		s.notice = "没有可覆盖的已完成图片"
		return
	}
	s.overwriting = true
	win := s.win
	go func() {
		choice, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: win, Type: mygo.MessageWarning, Title: "一键覆盖",
			Message: fmt.Sprintf("确定用压缩结果覆盖 %d 张原图吗？", len(targets)),
			Detail:  "此操作会替换原文件。",
			Buttons: []string{"取消", "全部覆盖"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || choice.Button != 1 {
			win.Update(func() {
				s.overwriting = false
				if err != nil {
					s.notice = "覆盖确认失败：" + err.Error()
				}
			})
			return
		}
		// 先统一置为保存中，卡片上的按钮随之收起，避免批量过程中重复点击。
		win.Update(func() {
			for _, item := range targets {
				item.Saving = true
			}
		})
		failed := 0
		for i, item := range targets {
			id := item.ID
			source, format := item.SourcePath, item.Format
			data := append([]byte(nil), item.Data...)
			err := overwriteTinyOriginal(source, format, data)
			if err != nil {
				failed++
			}
			done := i + 1
			name := filepath.Base(source)
			win.Update(func() {
				if current := s.item(id); current != nil {
					current.Saving = false
					if err == nil {
						current.OriginalSize = int64(len(data))
					}
				}
				if err != nil {
					s.notice = fmt.Sprintf("覆盖失败：%s（%s）", name, err.Error())
				} else {
					s.notice = fmt.Sprintf("正在覆盖 %d/%d：%s", done, len(targets), name)
				}
			})
		}
		win.Update(func() {
			s.overwriting = false
			if failed > 0 {
				s.notice = fmt.Sprintf("一键覆盖完成：成功 %d 张，失败 %d 张", len(targets)-failed, failed)
			} else {
				s.notice = fmt.Sprintf("已覆盖 %d 张原图", len(targets))
			}
		})
	}()
}

func (s *imageCompressSession) downloadZIP() {
	if s.zipping {
		return
	}
	var items []tinyZIPItem
	for _, item := range s.items {
		if item.Status == tinyDone && item.Selected {
			items = append(items, tinyZIPItem{Name: filepath.Base(item.SourcePath), Data: append([]byte(nil), item.Data...)})
		}
	}
	if len(items) == 0 {
		s.notice = "请先勾选已完成的图片"
		return
	}
	s.zipping = true
	win := s.win
	go func() {
		home, _ := os.UserHomeDir()
		defaultPath := filepath.Join(home, "compressed-"+time.Now().Format("20060102-150405")+".zip")
		output, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: "保存压缩图片 ZIP", DefaultPath: defaultPath,
			Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
		})
		if err == nil && output != "" {
			if !strings.EqualFold(filepath.Ext(output), ".zip") {
				output += ".zip"
			}
			err = writeTinyZIP(output, items)
		}
		win.Update(func() {
			s.zipping = false
			if err != nil {
				s.notice = "打包失败：" + err.Error()
			} else if output != "" {
				s.notice = "已打包：" + output
			}
		})
	}()
}

func (s *imageCompressSession) setEngine(engine string) {
	s.app.settings.ImageCompress.Engine = engine
	_ = s.app.persist()
	// 云端未配置时不要等用户逐张失败后才发现，直接弹出设置弹框。
	if engine == "tinypng" && !hasTinyPNGKey(s.app.settings.ImageCompress.TinyPNGKeys) {
		s.openSettings()
		return
	}
	// 切到云端算「打开云端视角」，按间隔检查一次额度；间隔没到就什么都不做。
	s.refreshQuotaIfDue()
}

func (s *imageCompressSession) saveNumberSetting(text string, field string) {
	if field == "maxEdge" && strings.TrimSpace(text) == "" {
		s.app.settings.ImageCompress.MaxEdge = 0
		_ = s.app.persist()
		return
	}
	value, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return
	}
	cfg := &s.app.settings.ImageCompress
	switch field {
	case "jpeg":
		if value < 1 || value > 100 {
			return
		}
		cfg.JPEGQuality = value
	case "webp":
		if value < 1 || value > 100 {
			return
		}
		cfg.WebPQuality = value
	case "maxEdge":
		if value < 0 || value > 16384 {
			return
		}
		cfg.MaxEdge = value
	case "png":
		if value < 0 || value > 6 {
			return
		}
		cfg.PNGLevel = value
	case "concurrency":
		if value < minCloudConcurrency || value > maxCloudConcurrency {
			return
		}
		cfg.CloudConcurrency = value
	case "quotaHours":
		// 0 是合法值（关闭自动刷新），所以只挡负数和过大值。
		if value < 0 || value > maxQuotaRefreshHours {
			return
		}
		cfg.QuotaRefreshHours = value
	}
	_ = s.app.persist()
}

// saveTinyPNGKey 只保留一把 Key：替换时沿用已记录的当月用量，避免误显示成新 Key 的额度。
func (s *imageCompressSession) saveTinyPNGKey() {
	key := strings.TrimSpace(s.newKey)
	if key == "" {
		return
	}
	cfg := &s.app.settings.ImageCompress
	usage, month := 0, ""
	if len(cfg.TinyPNGKeys) > 0 && cfg.TinyPNGKeys[0].Key == key {
		usage, month = cfg.TinyPNGKeys[0].Usage, cfg.TinyPNGKeys[0].UsageMonth
	} else {
		// 换成另一把 Key 时把刷新时间清零，否则新 Key 的额度要等间隔走完才会刷新。
		cfg.QuotaRefreshedAt = 0
	}
	cfg.TinyPNGKeys = []TinyPNGKey{{Key: key, Usage: usage, UsageMonth: month}}
	s.newKey = ""
	_ = s.app.persist()
	s.refreshQuotaIfDue()
}

// ---------------- 界面 ----------------

func (s *imageCompressSession) view(c *ui.Context) {
	ui.Themed(c, imageCompressTheme()).Fill().Background(tinyBg).Children(func() {
		ui.Column(c).Fill().Background(tinyBg).Children(func() {
			s.header(c)
			if s.notice != "" {
				ui.Row(c).Margin(tinyGap, 24, 0, 24).Padding(tinyGap, 12).Radius(8).Gap(tinyGap).
					Background(tinyAccentSoft).Border(1, tinyAccentLine).Children(func() {
					ui.Icon(c, icon("alert")).FontSize(15).TextColor(tinyAccentStr)
					ui.Text(c, s.notice).FontSize(11).TextColor(tinyAccentStr)
				})
			}
			s.toolView(c)
			if s.settingsOpen {
				ui.Modal(c, &s.settingsOpen, func() { s.settingsModal(c) })
			}
		})
	})
}

// openSettings 统一入口：每次打开都按已保存的配置回填草稿，避免上次未生效的输入残留。
func (s *imageCompressSession) openSettings() {
	s.syncSettingDrafts()
	s.settingsOpen = true
}

func (s *imageCompressSession) header(c *ui.Context) {
	ui.Row(c).Height(84).Padding(0, 24).Gap(tinyGap).AlignItems(ui.Center).DragWindow().Children(func() {
		iconTile(c, "image-compress", 40, 10, tinyText, tinySurface)
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, "图片压缩").FontSize(18).Bold().TextColor(tinyText)
			ui.Text(c, "批量压缩 PNG、JPEG 和 WebP，完成后可单张或打包下载").FontSize(11).TextColor(tinyTextMuted)
		})
		// 额度放在切换按钮左边：云模式是主用引擎，写在按钮上会把按钮撑宽，
		// 也让两个引擎按钮宽度不一致。本地模式下用不到云端额度，不显示。
		if remaining, ok := tinyPNGQuota(s.app.settings.ImageCompress.TinyPNGKeys); ok && s.app.settings.ImageCompress.Engine == "tinypng" {
			label, color := fmt.Sprintf("本月剩余 %d 次", remaining), tinyTextMuted
			if remaining == 0 {
				label, color = "本月额度已用完", tinyDanger
			}
			ui.Text(c, label).FontSize(11).TextColor(color)
		}
		s.engineButton(c, "tinypng", "TinyPNG 云")
		s.engineButton(c, "local", "本地压缩")
		// 设置入口只显示齿轮图标；文字保留为无障碍名和 Tooltip，不占按钮宽度。
		settings := ui.Button(c.Key("tiny-settings"), "").Label("压缩设置").Tooltip("压缩设置").
			Size(tinyBtnHeight, tinyBtnHeight).Padding(0).Radius(tinyBtnRadius).Background(tinySurface).Border(1, tinyLine)
		settings.Children(func() {
			ui.Icon(c, icon("settings")).FontSize(16).TextColor(tinyTextMuted)
		})
		if settings.Clicked() {
			s.openSettings()
		}
	})
}

func (s *imageCompressSession) toolView(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		s.queueView(c)
	})
}

func (s *imageCompressSession) engineButton(c *ui.Context, engine, label string) {
	button := ui.Button(c.Key("tiny-engine-"+engine), label).Height(tinyBtnHeight).Padding(0, tinyBtnPadX).Radius(tinyBtnRadius).
		Background(tinySurface).TextColor(tinyTextMuted).Border(1, tinyLine)
	if s.app.settings.ImageCompress.Engine == engine {
		// 选中态和主按钮共用同一支青：#67e8f9 那种亮青画在淡青底上会显得发荧光。
		button.Background(tinyAccentSoft).TextColor(tinyAccentStr).Border(1, tinyAccent).Bold()
	}
	if button.Clicked() {
		s.setEngine(engine)
	}
}

func (s *imageCompressSession) queueView(c *ui.Context) {
	done, selected, pending := 0, 0, 0
	for _, item := range s.items {
		switch item.Status {
		case tinyDone:
			done++
			if item.Selected {
				selected++
			}
		case tinyPending:
			pending++
		}
	}
	// 整块队列就是拖放区：从文件管理器拖进来直接入队，不再单独占一块拖放面板。
	panel := ui.Column(c).Margin(tinyGap, 24, 24, 24).Grow(1).MinHeight(0).Radius(12).
		Background(tinySurface).Border(1, tinyLine)
	if files := panel.DroppedFiles(); files != nil {
		// DroppedFiles 会消费本次原生拖放事件；添加只入队，不会未经确认上传云端。
		s.addPaths(files)
	}
	dragOver := panel.FileDragOver()
	if dragOver {
		panel.Border(2, tinyAccent).Background(tinyAccentSoft)
	}
	panel.Children(func() {
		ui.Row(c).Height(48).Padding(0, 16).Gap(tinyGap).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(tinyLine).Children(func() {
			ui.Text(c, "压缩队列").FontSize(14).Bold().TextColor(tinyText)
			ui.Text(c, fmt.Sprintf("%d 项", len(s.items))).FontSize(11).TextColor(tinyTextMuted)
			ui.Spacer(c)
			if pending > 0 && !s.running {
				ui.Text(c, fmt.Sprintf("%d 张等待压缩", pending)).FontSize(11).TextColor(tinyAccentStr)
			}
			zipLabel := fmt.Sprintf("打包下载选中（%d）", selected)
			if s.zipping {
				zipLabel = "正在打包…"
			}
			if tinySecondaryBtn(c, zipLabel).Disabled(selected == 0 || s.zipping).Clicked() {
				s.downloadZIP()
			}
			clear := tinyDangerBtn(c, "清空队列").Disabled(len(s.items) == 0 || s.running)
			if clear.Clicked() {
				s.clearQueue()
			}
			// 覆盖会替换原文件，按钮保持描边样式与「打包下载选中」同级，避免被当成普通次要操作。
			overwrite := tinySecondaryBtn(c, "一键覆盖").Disabled(done == 0 || s.running || s.overwriting)
			if overwrite.Clicked() {
				s.overwriteAll()
			}
			// 选图和压缩挨在一起放在最右侧：拖放区合并进队列后，这里是唯一的入队入口。
			if tinyPrimaryBtn(c, "选择图片").Clicked() {
				s.chooseImages()
			}
			// 队列里没有等待项时这个按钮变成「重压已有的图」，所以只要队列非空就能点。
			start := tinySecondaryBtn(c, "开始压缩").Disabled(len(s.items) == 0 || s.running)
			if start.Clicked() {
				s.startAll()
			}
		})
		if len(s.items) == 0 {
			ui.Column(c).Grow(1).Center().Gap(tinyGap).Children(func() {
				ui.Box(c).Size(36, 36).Center().Radius(10).Background(tinyAccentSoft).Children(func() {
					ui.Icon(c, icon("upload")).FontSize(18).TextColor(tinyAccent)
				})
				ui.Text(c, "把图片拖到这里").FontSize(13).Bold().TextColor(tinyText)
				ui.Text(c, "支持 PNG / JPEG / WebP，可批量拖入或点「选择图片」").FontSize(11).TextColor(tinyTextMuted)
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(tinyGap, 16).Gap(tinyGap).Children(func() {
				// 一行两列：卡片等宽，奇数张时最后一行用等宽空盒占位，
				// 否则最后一张卡片会被拉伸成整行。占位块要复刻卡片的
				// 主轴基准（水平内边距 + 边框），裸 Box 基准为 0，
				// 末行卡片会多分半个基准的宽度（同名问题见 homeFeaturesGroup）。
				for i := 0; i < len(s.items); i += 2 {
					ui.Row(c).Gap(tinyGap).AlignItems(ui.Stretch).Children(func() {
						s.itemCard(c, s.items[i])
						if i+1 < len(s.items) {
							s.itemCard(c, s.items[i+1])
						} else {
							ui.Box(c).Padding(0, 12).Border(1, ui.Color{}).Grow(1)
						}
					})
				}
			})
		})
		ui.Row(c).Height(32).Padding(0, 16).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(tinyLine).Children(func() {
			ui.Text(c, fmt.Sprintf("已完成 %d/%d · 已选 %d", done, len(s.items), selected)).FontSize(10).TextColor(tinyTextMuted)
		})
	})
}

// tinyIconBtn 是队列卡片上的图标按钮：文字只作为无障碍名和 Tooltip，
// 不占宽度——一张卡片里最多三个操作，文字按钮会把文件名挤成省略号。
func tinyIconBtn(c *ui.Context, key, iconName, label string, primary bool) ui.Element {
	btn := ui.Button(c.Key(key), "").Label(label).Tooltip(label).
		Size(tinyBtnHeight, tinyBtnHeight).Padding(0).Radius(tinyBtnRadius)
	color := tinyTextMuted
	if primary {
		btn = btn.Background(tinyAccent).Border(1, tinyAccent)
		color = tinySurface
	} else {
		btn = btn.Background(tinySurface).Border(1, tinyLine)
	}
	h := btn
	h.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(15).TextColor(color)
	})
	return h
}

// itemCard 是队列里的一张卡片：勾选、缩略图、文案和操作按钮排在同一行，
// 按钮不再单独占一行，卡片高度只由内容决定。
func (s *imageCompressSession) itemCard(c *ui.Context, item *imageCompressItem) {
	ui.Row(c.Key(fmt.Sprintf("tiny-item-%d", item.ID))).Grow(1).MinWidth(0).
		Padding(tinyGap, 12).Radius(8).Background(tinySoft).Border(1, tinyLine).
		Gap(tinyGap).AlignItems(ui.Center).Children(func() {
		if item.Status == tinyDone {
			ui.Checkbox(c, &item.Selected, "")
		}
		if item.Thumb != nil {
			ui.Image(c, item.Thumb).Size(40, 40)
		} else {
			ui.Box(c).Size(40, 40).Center().Radius(8).Background(tinySurface).Border(1, tinyLine).Children(func() {
				if item.Status == tinyProcessing {
					ui.Spinner(c)
				} else {
					ui.Icon(c, icon("file")).FontSize(16).TextColor(tinyTextMuted)
				}
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, filepath.Base(item.SourcePath)).FontSize(12).Bold().TextColor(tinyText).MaxLines(1)
			detail := fmt.Sprintf("%s · %s", strings.ToUpper(item.Format), formatByteSize(item.OriginalSize))
			if item.Status == tinyDone {
				// 编码结果不比原图小时我们保留原字节，这时显示「减少 0%」会让人以为没生效。
				if len(item.Data) >= int(item.OriginalSize) {
					detail = fmt.Sprintf("%s · 已是最小，未再压缩", formatByteSize(item.OriginalSize))
				} else {
					percent := compressionPercent(item.OriginalSize, len(item.Data))
					detail = fmt.Sprintf("%s → %s · 减少 %d%%", formatByteSize(item.OriginalSize), formatByteSize(int64(len(item.Data))), percent)
				}
				if item.Width > 0 && item.Height > 0 {
					detail += fmt.Sprintf(" · %d×%d", item.Width, item.Height)
				}
			}
			ui.Text(c, detail).FontSize(11).TextColor(tinyTextMuted).MaxLines(1)
			// 每种状态都保留一行状态文字，卡片高度才不会因为压缩完成而缩一截。
			switch item.Status {
			case tinyPending:
				ui.Text(c, "等待压缩").FontSize(10).TextColor(tinyTextMuted)
			case tinyDone:
				ui.Text(c, "已完成").FontSize(10).TextColor(tinySuccess)
			case tinyProcessing:
				ui.Text(c, "正在压缩…").FontSize(10).TextColor(tinyAccentStr)
			case tinyError:
				ui.Text(c, item.Err).FontSize(10).TextColor(tinyDanger).MaxLines(2)
			}
		})
		ui.Row(c).Gap(tinyGap).AlignItems(ui.Center).Children(func() {
			k := func(name string) string { return fmt.Sprintf("tiny-item-%d-%s", item.ID, name) }
			if item.Saving {
				ui.Text(c, "保存中…").FontSize(10).TextColor(tinyTextMuted)
				return
			}
			switch item.Status {
			case tinyPending:
				if tinyIconBtn(c, k("run"), "zap", "压缩", true).Disabled(s.running).Clicked() {
					s.startOne(item.ID)
				}
			case tinyProcessing:
				// 压缩中保留占位按钮：否则这一格会整块消失，同一行的其它卡片跟着变窄跳一下。
				tinyIconBtn(c, k("run"), "zap", "压缩中", true).Disabled(true)
			case tinyDone:
				if tinyIconBtn(c, k("download"), "download", "下载", true).Clicked() {
					s.download(item.ID, false)
				}
				if tinyIconBtn(c, k("overwrite"), "replace", "覆盖原图", false).Clicked() {
					s.download(item.ID, true)
				}
			case tinyError:
				if tinyIconBtn(c, k("retry"), "refresh", "重试", false).Disabled(s.running).Clicked() {
					s.retry(item.ID)
				}
			}
			// 压缩中也能移除：结果回来时 item 已经不在队列里，会自动丢弃（Generation 兜底）。
			if tinyIconBtn(c, k("remove"), "trash", "移除", false).Clicked() {
				s.remove(item.ID)
			}
		})
	})
}

// settingsModal 是压缩设置弹框。关闭只依赖右上角图标和点击遮罩/Esc，
// 不再单独放「关闭」按钮——系统窗口本身已有关闭入口。
func (s *imageCompressSession) settingsModal(c *ui.Context) {
	ui.Column(c).Width(620).Gap(16).Padding(4).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "压缩设置").FontSize(21).Bold().TextColor(tinyText)
				ui.Text(c, "参数保存在本机，并应用于之后开始的任务").FontSize(11).TextColor(tinyTextMuted)
			})
			// 图标按钮统一走 tinyIconBtn：Button 默认内边距会把图标挤偏，必须自己清零。
			if tinyIconBtn(c, "tiny-settings-close", "close", "关闭", false).Clicked() {
				s.settingsOpen = false
			}
		})
		ui.Scroll(c).MaxHeight(520).Children(func() { s.settingsView(c) })
	})
}

// settingsView 是压缩设置弹框的全部内容，本地参数、Key 都放在同一张卡片里，
// 避免为一段参数再拆一张子卡片。
func (s *imageCompressSession) settingsView(c *ui.Context) {
	ui.Column(c).Padding(16).Gap(16).Radius(12).Background(tinySurface).Border(1, tinyLine).Children(func() {
		ui.Row(c).Gap(tinyGap).Children(func() {
			s.engineButton(c, "local", "本地压缩（默认）")
			s.engineButton(c, "tinypng", "TinyPNG 云")
		})
		ui.Text(c, "本地模式完全离线；TinyPNG 模式会将图片上传到第三方服务。").FontSize(11).TextColor(tinyTextMuted)
		if s.app.settings.ImageCompress.Engine == "tinypng" {
			s.tinyPNGSettings(c)
			return
		}
		ui.Row(c).Gap(16).Children(func() {
			s.numberField(c, "PNG 优化级别（0–6）", &s.pngLevelText, "3", "0 不优化，6 压缩率最高最慢；索引色一律最高压缩", "png")
			s.numberField(c, "JPEG 质量（1–100）", &s.jpegQualityText, "80", "数值越高画质越好，压缩后越小", "jpeg")
		})
		ui.Row(c).Gap(16).Children(func() {
			s.numberField(c, "WebP 质量（1–100）", &s.webpQualityText, "80", "数值越高画质越好，压缩后越小", "webp")
			s.numberField(c, "最长边像素（0 不限制）", &s.maxEdgeText, "0", "限制图片最长边，同时缩放并压缩", "maxEdge")
		})
		// 无损编码对切图几乎无效，量化到 256 色才是本地压缩的主要收益，所以默认勾选。
		if ui.Checkbox(c, &s.app.settings.ImageCompress.PNGLossy, "PNG 有损量化（256 色）").Changed() {
			_ = s.app.persist()
		}
		ui.Text(c, "颜色数超过 256 的切图会量化到 256 色，画质有轻微损失，体积通常再降一半以上；关闭后只做无损压缩。").
			FontSize(10).TextColor(tinyTextMuted)
	})
}

func (s *imageCompressSession) numberField(c *ui.Context, label string, value *string, placeholder, hint, field string) {
	ui.Column(c).Grow(1).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(tinyTextSoft)
		if input := ui.TextInput(c, value).Placeholder(placeholder).Height(tinyBtnHeight); input.Changed() {
			s.saveNumberSetting(*value, field)
		}
		if hint != "" {
			ui.Text(c, hint).FontSize(10).TextColor(tinyTextMuted)
		}
	})
}

// tinyPNGQuota 按保存的当月用量反推剩余次数。没有 Key 时不显示；
// 从没用过云压缩时 Usage 是 0，显示的是满额。
func tinyPNGQuota(keys []TinyPNGKey) (int, bool) {
	if len(keys) == 0 || strings.TrimSpace(keys[0].Key) == "" {
		return 0, false
	}
	remaining := tinyPNGFreeQuota - keys[0].Usage
	if remaining < 0 {
		remaining = 0
	}
	return remaining, true
}

// tinyPNGSettings 只维护一把 Key：云端模式的 Key 是账号级凭据，多把轮换对个人使用没有意义。
func (s *imageCompressSession) tinyPNGSettings(c *ui.Context) {
	keys := s.app.settings.ImageCompress.TinyPNGKeys
	if len(keys) == 0 {
		ui.Text(c, "尚未配置 Key，云端模式无法使用。").FontSize(11).TextColor(tinyDanger)
	} else {
		ui.Row(c).Padding(tinyGap, 12).Radius(8).Background(tinySoft).
			Gap(tinyGap).AlignItems(ui.Center).Children(func() {
			ui.Text(c, maskTinyPNGKey(keys[0].Key)).FontSize(12).TextColor(tinyText).Grow(1)
			ui.Text(c, fmt.Sprintf("本月已用 %d/%d", keys[0].Usage, tinyPNGFreeQuota)).FontSize(11).TextColor(tinyTextMuted)
			if tinyGhostBtn(c, "移除").TextColor(tinyDanger).Clicked() {
				s.app.settings.ImageCompress.TinyPNGKeys = nil
				_ = s.app.persist()
			}
		})
	}
	ui.Row(c).Gap(tinyGap).Children(func() {
		ui.TextInput(c, &s.newKey).Placeholder("粘贴 TinyPNG API Key").Height(tinyBtnHeight).Grow(1)
		if tinyPrimaryBtn(c, "保存 Key").Clicked() {
			s.saveTinyPNGKey()
		}
	})
	s.numberField(c, "同时压缩张数（1–6）", &s.concurrencyText, strconv.Itoa(defaultCloudConcurrency),
		"建议 3 张：每张都要上传和下载，并发 3 就能省掉大半等待；再高容易触发 TinyPNG 限流，5 以上提速不明显",
		"concurrency")
	s.numberField(c, "额度刷新间隔（小时，0 关闭）", &s.quotaRefreshText, strconv.Itoa(defaultQuotaRefreshHours),
		"只在打开压缩窗口时检查：距上次刷新超过这个间隔才重新取一次；到点上传一张 1×1 PNG 读取当月用量，服务端压不动，不计费",
		"quotaHours")
}

// thumbnailMaxEdge 是队列缩略图的最长边：卡片上只显示 40 点，按 2 倍屏取 96，
// 再大只会让批量选图时多占内存。
const thumbnailMaxEdge = 96

// thumbnailFromBytes 把图片缩成小图再编码成位图：直接给 ui.DecodeBitmap 原图
// 会让队列里每张图都保留一份整图纹理，一次选几十张时首帧和内存都吃不消。
func thumbnailFromBytes(data []byte, format string) (*ui.Bitmap, error) {
	img, err := decodeCompressImage(data, format)
	if err != nil {
		return nil, err
	}
	width, height := scaledSize(img.Bounds().Dx(), img.Bounds().Dy(), thumbnailMaxEdge)
	small := image.NewNRGBA(image.Rect(0, 0, width, height))
	xdraw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, small); err != nil {
		return nil, err
	}
	return ui.DecodeBitmap(buf.Bytes())
}

// loadThumbnails 在后台串行给新加入的图片补缩略图：读盘解码都比一帧慢，
// 并发解码反而会拖住主线程；缩略图失败只影响观感，不报错。
func (s *imageCompressSession) loadThumbnails(items []*imageCompressItem) {
	win := s.win
	if win == nil || len(items) == 0 {
		return
	}
	for _, item := range items {
		if s.ctx.Err() != nil {
			return
		}
		id, source, format := item.ID, item.SourcePath, item.Format
		data, err := os.ReadFile(source)
		if err != nil {
			continue
		}
		thumb, err := thumbnailFromBytes(data, format)
		if err != nil || thumb == nil {
			continue
		}
		win.Update(func() {
			// 压缩完成时可能已经写入压缩后的缩略图，后者优先。
			if target := s.item(id); target != nil && target.Thumb == nil {
				target.Thumb = thumb
			}
		})
	}
}

func formatByteSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	value := float64(size) / 1024
	unit := "KB"
	if value >= 1024 {
		value /= 1024
		unit = "MB"
	}
	return fmt.Sprintf("%.1f %s", value, unit)
}

func compressionPercent(original int64, compressed int) int {
	if original <= 0 || compressed >= int(original) {
		return 0
	}
	return int((1 - float64(compressed)/float64(original)) * 100)
}
