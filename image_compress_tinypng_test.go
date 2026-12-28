//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestTinyPNGKeyRotationAndUsage(t *testing.T) {
	var mu sync.Mutex
	var users []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, key, ok := r.BasicAuth()
		if !ok {
			t.Error("TinyPNG 请求缺少 Basic Auth")
		}
		mu.Lock()
		users = append(users, key)
		mu.Unlock()
		switch r.URL.Path {
		case "/shrink":
			if key == "bad-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Compression-Count", "42")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"input":  map[string]any{"width": 100, "height": 80},
				"output": map[string]any{"url": server.URL + "/output", "width": 100, "height": 80},
			})
		case "/output":
			_, _ = w.Write([]byte("compressed-image"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL + "/shrink"
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "bad-key"}, {Key: "good-key"}})
	result, err := engine.Compress(context.Background(), []byte("input"), imageFormatPNG, imageCompressOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Data) != "compressed-image" || result.KeyIndex != 1 || result.Usage != 42 {
		t.Fatalf("轮换或用量结果不正确：%+v", result)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(users, ",") != "bad-key,good-key,good-key" {
		t.Fatalf("请求认证顺序异常：%v", users)
	}
}

func TestTinyPNGResizeTransform(t *testing.T) {
	var server *httptest.Server
	var resized bytes.Buffer
	if err := png.Encode(&resized, image.NewRGBA(image.Rect(0, 0, 39, 20))); err != nil {
		t.Fatal(err)
	}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shrink":
			w.Header().Set("Compression-Count", "7")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"input":  map[string]any{"width": 200, "height": 100},
				"output": map[string]any{"url": server.URL + "/original", "width": 200, "height": 100},
			})
		case "/original":
			if r.Method != http.MethodPost {
				t.Errorf("缩放应 POST 到 output.url，实际 %s", r.Method)
			}
			var body map[string]map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			if body["resize"]["width"] != float64(40) || body["resize"]["height"] != float64(20) {
				t.Errorf("缩放参数不正确：%+v", body)
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Image-Width", "39")
			w.Header().Set("Image-Height", "20")
			w.Header().Set("Compression-Count", "8")
			_, _ = w.Write(resized.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL + "/shrink"
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "key"}})
	result, err := engine.Compress(context.Background(), []byte("input"), imageFormatPNG, imageCompressOptions{MaxEdge: 40})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Data, resized.Bytes()) || result.Usage != 8 || result.Width != 39 || result.Height != 20 {
		t.Fatalf("云端缩放未生效：%+v", result)
	}
}

func TestTinyPNGErrorsDoNotLeakFullKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	key := "test-key-12345678"
	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: key}})
	_, err := engine.Compress(context.Background(), []byte("input"), imageFormatPNG, imageCompressOptions{})
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("错误不能泄露完整 Key：%v", err)
	}
	if !strings.Contains(err.Error(), "429") {
		t.Fatalf("应保留配额错误上下文：%v", err)
	}
}

func TestTinyPNGProbeImage(t *testing.T) {
	if len(tinyPNGProbePNG) != 70 {
		t.Fatalf("探针图片应为 70 字节，实际 %d", len(tinyPNGProbePNG))
	}
	if got := http.DetectContentType(tinyPNGProbePNG); got != "image/png" {
		t.Fatalf("探针图片类型不对：%s", got)
	}
}

func TestTinyPNGProbeUsageReadsHeaderWithoutDownload(t *testing.T) {
	var mu sync.Mutex
	var total int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		total++
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/shrink" {
			t.Errorf("探测只应发一次 POST /shrink，实际 %s %s", r.Method, r.URL.Path)
		}
		if user, key, ok := r.BasicAuth(); !ok || user != "api" || key != "probe-key" {
			t.Errorf("探测的认证头不对：%s/%s", user, key)
		}
		if got := r.Header.Get("Content-Type"); got != "image/png" {
			t.Errorf("探测应声明 image/png，实际 %s", got)
		}
		if r.ContentLength != int64(len(tinyPNGProbePNG)) {
			t.Errorf("探测上传体积不对：%d", r.ContentLength)
		}
		w.Header().Set("Compression-Count", "37")
		// 故意给一个会失败的 output 地址：真的去下载就会报错，从而暴露多发的请求。
		_ = json.NewEncoder(w).Encode(map[string]any{"output": map[string]any{"url": "http://127.0.0.1:1/should-not-fetch"}})
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL + "/shrink"
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "probe-key"}})
	usage, key, err := engine.probeUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage != 37 || key != "probe-key" {
		t.Fatalf("探测结果不对：usage=%d key=%s", usage, key)
	}
	mu.Lock()
	defer mu.Unlock()
	if total != 1 {
		t.Fatalf("探测只能发一次请求，实际 %d 次", total)
	}
}

func TestTinyPNGProbeUsageRotatesKeysOn401(t *testing.T) {
	var mu sync.Mutex
	var users []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, key, _ := r.BasicAuth()
		mu.Lock()
		users = append(users, key)
		mu.Unlock()
		if key == "bad-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Compression-Count", "42")
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "bad-key"}, {Key: "good-key"}})
	usage, key, err := engine.probeUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage != 42 || key != "good-key" {
		t.Fatalf("失效 Key 应轮换到下一把：usage=%d key=%s", usage, key)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(users, ",") != "bad-key,good-key" {
		t.Fatalf("请求认证顺序异常：%v", users)
	}
}

func TestTinyPNGProbeUsageRejectsMissingCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "probe-key"}})
	// 缺头必须报错：当成 0 会把跨月后的用量清零。
	if _, _, err := engine.probeUsage(context.Background()); err == nil {
		t.Fatal("缺少 Compression-Count 时应返回错误")
	}
}

func TestTinyPNGProbeUsageRespectsCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	oldEndpoint := tinyPNGEndpoint
	tinyPNGEndpoint = server.URL
	defer func() { tinyPNGEndpoint = oldEndpoint }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	engine := newTinyPNGCompressor(server.Client(), []TinyPNGKey{{Key: "probe-key"}})
	if _, _, err := engine.probeUsage(ctx); err == nil {
		t.Fatal("取消后应返回错误")
	}
}

func TestTinyPNGRequiresKey(t *testing.T) {
	engine := newTinyPNGCompressor(nil, nil)
	_, err := engine.Compress(context.Background(), []byte("input"), imageFormatJPEG, imageCompressOptions{})
	if err == nil || !strings.Contains(err.Error(), "API Key") {
		t.Fatalf("缺少 Key 应给出配置提示：%v", err)
	}
}

func TestMaskTinyPNGKey(t *testing.T) {
	if got := maskTinyPNGKey("1234"); got != "***" {
		t.Fatal(got)
	}
	if got := fmt.Sprintf("%s", maskTinyPNGKey("12345678")); got != "1234***78" {
		t.Fatal(got)
	}
}
