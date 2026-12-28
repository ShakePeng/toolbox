//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const tinyPNGMaxResponseSize = 128 << 20 // 防止异常响应把内存撑爆。

// tinyPNGFreeQuota 是 TinyPNG 免费账号每月可用的压缩次数。API 只在成功压缩后回传
// Compression-Count（当月已用），拿不到账号上限，所以剩余额度只能按免费额度反推；
// 付费账号的剩余量会显示得偏保守。
const tinyPNGFreeQuota = 500

// bumpTinyPNGUsage 用服务端回传的 Compression-Count 对账。实测（2026-12）三条计费规则：
// 压不动的图不计费、同一张图 8 小时内重复上传不再计费、真正的压缩当月只加一次，
// 所以「压了 14 张只涨 3 次」是服务端的真实结果，本地按成功张数累加反而会多记。
// 计数在同一月内单调递增，只做「不后退」的最大值合并，避免并发下乱序返回的旧值覆盖新值。
func bumpTinyPNGUsage(key *TinyPNGKey, serverUsage int, now time.Time) {
	month := now.Format("2006-01")
	if key.UsageMonth != month {
		// 跨月服务端计数会归零，本地跟着从头算，否则上个月的数字会一直压着。
		key.Usage, key.UsageMonth = 0, month
	}
	if serverUsage > key.Usage {
		key.Usage = serverUsage
	}
}

// setTinyPNGUsage 用于主动探测：探测拿到的是服务端当下的完整计数，可以直接覆盖本地值。
// 和压缩响应的区别在于探测没有并发乱序问题，反而必须能纠正历史上多记的数字
// （2.0.2 的本地累加把不计费的图也算进去了，取最大值永远修不回来）。
func setTinyPNGUsage(key *TinyPNGKey, serverUsage int, now time.Time) {
	month := now.Format("2006-01")
	if key.UsageMonth != month {
		key.Usage, key.UsageMonth = 0, month
	}
	key.Usage = serverUsage
}

// tinyPNGProbePNGBase64 是 70 字节的 1×1 透明 PNG。TinyPNG 对它压不动（实测 2026-12：
// 上传后体积不变、Compression-Count 不动），但响应头仍会带当月计数，用来零成本刷额度。
// 内嵌成常量而不是加资源文件，省得为 70 字节多一个 embed。
const tinyPNGProbePNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

var tinyPNGProbePNG = func() []byte {
	data, err := base64.StdEncoding.DecodeString(tinyPNGProbePNGBase64)
	if err != nil {
		panic("tinyPNG 探针图片 base64 损坏：" + err.Error())
	}
	return data
}()

// tinyPNGEndpoint 是包级变量，测试用 httptest 替换，不访问真实服务。
var tinyPNGEndpoint = "https://api.tinify.com/shrink"

type tinyPNGCompressor struct {
	client *http.Client
	keys   []TinyPNGKey
}

type tinyPNGReply struct {
	Input struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"input"`
	Output struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"output"`
	Error   string `json:"error"`
	Message string `json:"message"`
}

func newTinyPNGCompressor(client *http.Client, keys []TinyPNGKey) *tinyPNGCompressor {
	if client == nil {
		client = newHTTPClient(false)
		client.Timeout = 120 * time.Second
	}
	return &tinyPNGCompressor{client: client, keys: keys}
}

func (t *tinyPNGCompressor) Compress(ctx context.Context, input []byte, format string, opts imageCompressOptions) (imageCompressResult, error) {
	if len(t.keys) == 0 {
		return imageCompressResult{}, fmt.Errorf("请先在压缩设置中添加 TinyPNG API Key")
	}
	var failures []string
	for i, item := range t.keys {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		result, retry, err := t.compressWithKey(ctx, input, format, opts, key)
		if err == nil {
			result.KeyIndex = i
			return result, nil
		}
		if ctx.Err() != nil {
			return imageCompressResult{}, ctx.Err()
		}
		if !retry {
			return imageCompressResult{}, err
		}
		failures = append(failures, fmt.Sprintf("%s：%v", maskTinyPNGKey(key), err))
	}
	if len(failures) > 0 {
		return imageCompressResult{}, fmt.Errorf("TinyPNG 不可用（%s）", strings.Join(failures, "；"))
	}
	return imageCompressResult{}, fmt.Errorf("请先填写有效的 TinyPNG API Key")
}

// compressWithKey 的 retry 仅对无效 Key 和配额耗尽为 true；普通网络错误
// 不应被多 Key 掩盖成一次又一次相同的上传。
func (t *tinyPNGCompressor) compressWithKey(ctx context.Context, input []byte, format string, opts imageCompressOptions, key string) (imageCompressResult, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tinyPNGEndpoint, bytes.NewReader(input))
	if err != nil {
		return imageCompressResult{}, false, err
	}
	req.SetBasicAuth("api", key)
	req.Header.Set("Content-Type", "image/"+format)
	resp, err := t.client.Do(req)
	if err != nil {
		return imageCompressResult{}, false, fmt.Errorf("上传图片失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusTooManyRequests {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
		return imageCompressResult{}, true, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var reply tinyPNGReply
	if err := decodeTinyPNGReply(resp.Body, &reply); err != nil {
		return imageCompressResult{}, false, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(reply.Message)
		if msg == "" {
			msg = strings.TrimSpace(reply.Error)
		}
		if msg == "" {
			msg = resp.Status
		}
		return imageCompressResult{}, false, fmt.Errorf("TinyPNG：%s", msg)
	}
	if reply.Output.URL == "" {
		return imageCompressResult{}, false, fmt.Errorf("TinyPNG 未返回压缩结果")
	}
	usage, _ := strconv.Atoi(resp.Header.Get("Compression-Count"))

	outputURL := reply.Output.URL
	width, height := reply.Output.Width, reply.Output.Height
	if opts.MaxEdge > 0 {
		targetW, targetH := scaledSize(reply.Input.Width, reply.Input.Height, opts.MaxEdge)
		if targetW != reply.Input.Width || targetH != reply.Input.Height {
			resized, err := t.resize(ctx, outputURL, key, targetW, targetH)
			resized.Usage = max(usage, resized.Usage)
			return resized, false, err
		}
	}
	data, err := t.download(ctx, outputURL, key)
	if err != nil {
		return imageCompressResult{}, false, err
	}
	return imageCompressResult{Data: data, Width: width, Height: height, Usage: usage, KeyIndex: -1}, false, nil
}

// probeUsage 用一张压不动的 1×1 PNG 探一次当月用量，返回服务端计数和本次实际使用的 Key。
// 调用方要按返回的 Key 找配置里的那一项：探测期间用户可能已经把 Key 换掉了。
// 只发一次 POST /shrink，读响应头就结束，不解析 output、不下载压缩结果。
func (t *tinyPNGCompressor) probeUsage(ctx context.Context) (int, string, error) {
	if len(t.keys) == 0 {
		return 0, "", fmt.Errorf("请先在压缩设置中添加 TinyPNG API Key")
	}
	var failures []string
	for _, item := range t.keys {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		usage, retry, err := t.probeUsageWithKey(ctx, key)
		if err == nil {
			return usage, key, nil
		}
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		if !retry {
			return 0, "", err
		}
		failures = append(failures, fmt.Sprintf("%s：%v", maskTinyPNGKey(key), err))
	}
	if len(failures) > 0 {
		return 0, "", fmt.Errorf("TinyPNG 额度刷新失败（%s）", strings.Join(failures, "；"))
	}
	return 0, "", fmt.Errorf("请先填写有效的 TinyPNG API Key")
}

// probeUsageWithKey 的 retry 语义与 compressWithKey 一致：只有失效 Key（401）和
// 限流（429）才换下一把，网络错误直接返回，避免同一个请求反复上传。
func (t *tinyPNGCompressor) probeUsageWithKey(ctx context.Context, key string) (int, bool, error) {
	// 探针体积小，限个超时，别让额度刷新卡住窗口。
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tinyPNGEndpoint, bytes.NewReader(tinyPNGProbePNG))
	if err != nil {
		return 0, false, err
	}
	req.SetBasicAuth("api", key)
	req.Header.Set("Content-Type", "image/png")
	resp, err := t.client.Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("刷新额度失败：%w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusTooManyRequests {
		return 0, true, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false, fmt.Errorf("TinyPNG：%s", resp.Status)
	}
	// 头缺失或非法必须报错：当成 0 会把跨月后的用量清零。
	raw := strings.TrimSpace(resp.Header.Get("Compression-Count"))
	if raw == "" {
		return 0, false, fmt.Errorf("TinyPNG 未返回 Compression-Count")
	}
	usage, err := strconv.Atoi(raw)
	if err != nil || usage < 0 {
		return 0, false, fmt.Errorf("TinyPNG 返回的 Compression-Count 非法：%q", raw)
	}
	return usage, false, nil
}

func (t *tinyPNGCompressor) resize(ctx context.Context, url, key string, width, height int) (imageCompressResult, error) {
	body, _ := json.Marshal(map[string]any{
		"resize": map[string]any{"method": "fit", "width": width, "height": height},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return imageCompressResult{}, err
	}
	req.SetBasicAuth("api", key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return imageCompressResult{}, fmt.Errorf("TinyPNG 缩放失败：%w", err)
	}
	defer resp.Body.Close()
	// 缩放成功直接返回图片，只有上传接口才返回下载地址。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return imageCompressResult{}, fmt.Errorf("TinyPNG 缩放失败：%s", resp.Status)
	}
	data, err := readTinyPNGImage(resp.Body)
	if err != nil {
		return imageCompressResult{}, err
	}
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return imageCompressResult{}, fmt.Errorf("TinyPNG 缩放结果不是图片")
	}
	w, _ := strconv.Atoi(resp.Header.Get("Image-Width"))
	h, _ := strconv.Atoi(resp.Header.Get("Image-Height"))
	if w > 0 && h > 0 {
		width, height = w, h
	}
	usage, _ := strconv.Atoi(resp.Header.Get("Compression-Count"))
	return imageCompressResult{Data: data, Width: width, Height: height, Usage: usage, KeyIndex: -1}, nil
}

func (t *tinyPNGCompressor) download(ctx context.Context, url, key string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("api", key)
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载压缩结果失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载压缩结果失败：HTTP %d", resp.StatusCode)
	}
	return readTinyPNGImage(resp.Body)
}

func readTinyPNGImage(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, tinyPNGMaxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("读取压缩结果失败：%w", err)
	}
	if len(data) > tinyPNGMaxResponseSize {
		return nil, fmt.Errorf("压缩结果超过 128MB，已中止下载")
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("TinyPNG 返回了空图片")
	}
	return data, nil
}

func decodeTinyPNGReply(r io.Reader, reply *tinyPNGReply) error {
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(reply); err != nil {
		return fmt.Errorf("解析 TinyPNG 响应失败：%w", err)
	}
	return nil
}

func maskTinyPNGKey(key string) string {
	if len(key) <= 6 {
		return "***"
	}
	return key[:4] + "***" + key[len(key)-2:]
}
