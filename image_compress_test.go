//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/gen2brain/webp"
)

func testImageBytes(t *testing.T, format string, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 11), B: uint8(x * y), A: 255})
		}
	}
	var out bytes.Buffer
	var err error
	switch format {
	case imageFormatJPEG:
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 95})
	case imageFormatPNG:
		err = png.Encode(&out, img)
	case imageFormatWebP:
		err = webp.Encode(&out, img, webp.Options{Quality: 90})
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestLocalImageCompressorFormats(t *testing.T) {
	opts := imageCompressOptions{JPEGQuality: 80, WebPQuality: 80, PNGLevel: 6}
	for _, format := range []string{imageFormatJPEG, imageFormatPNG, imageFormatWebP} {
		t.Run(format, func(t *testing.T) {
			input := testImageBytes(t, format, 96, 64)
			result, err := (localImageCompressor{}).Compress(context.Background(), input, format, opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Data) == 0 || result.Width != 96 || result.Height != 64 || result.KeyIndex != -1 {
				t.Fatalf("压缩结果异常：%+v", result)
			}
			if _, err := decodeCompressImage(result.Data, format); err != nil {
				t.Fatalf("压缩结果无法解码：%v", err)
			}
		})
	}
}

// 平色 PNG（界面切图、图标）只有转成索引色才压得动，而且必须逐像素无损。
func TestLocalImageCompressorPalettizesFlatPNG(t *testing.T) {
	palette := []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 32, G: 96, B: 160, A: 255},
		{R: 12, G: 18, B: 24, A: 120},
	}
	src := image.NewNRGBA(image.Rect(0, 0, 240, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			src.SetNRGBA(x, y, palette[(x/16+y/16)%len(palette)])
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	input := raw.Bytes()

	result, err := (localImageCompressor{}).Compress(context.Background(), input, imageFormatPNG, imageCompressOptions{PNGLevel: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) >= len(input)/2 {
		t.Fatalf("平色 PNG 应至少压掉一半，实际 %d → %d", len(input), len(result.Data))
	}
	decoded, err := decodeCompressImage(result.Data, imageFormatPNG)
	if err != nil {
		t.Fatalf("压缩结果无法解码：%v", err)
	}
	if _, ok := decoded.(*image.Paletted); !ok {
		t.Fatalf("平色 PNG 应输出索引色，实际 %T", decoded)
	}
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			want := src.NRGBAAt(x, y)
			got := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
			if got != want {
				t.Fatalf("索引色编码改变了像素 (%d,%d)：want %v, got %v", x, y, want, got)
			}
		}
	}
}

// 关掉有损量化时，颜色超过 256 的图保持真彩色，压缩结果仍要能解码且不比原图大。
func TestLocalImageCompressorKeepsTruecolorPNG(t *testing.T) {
	input := testImageBytes(t, imageFormatPNG, 96, 64)
	result, err := (localImageCompressor{}).Compress(context.Background(), input, imageFormatPNG, imageCompressOptions{PNGLevel: 6})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) > len(input) {
		t.Fatalf("压缩结果不应大于原图：%d > %d", len(result.Data), len(input))
	}
	if pngPalettedImage(mustDecodePNG(t, input)) != nil {
		t.Fatal("测试图颜色数应超过调色板容量")
	}
}

// 有损量化要能压动颜色超过 256 的切图，同时保留透明区域。
// 测试图按真实切图的样子造：左边留透明，右边是上千种颜色的平色块，
// 色块有明确边界（deflate 压得动），颜色数又超出调色板上限。
func TestLocalImageCompressorQuantizesTruecolorPNG(t *testing.T) {
	const width, height, block = 400, 200, 4
	src := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if x < 60 {
				src.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			seed := uint32((x/block)*73856093) ^ uint32((y/block)*19349663)
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(seed >> 3), G: uint8(seed >> 11), B: uint8(seed >> 19), A: 255,
			})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	input := raw.Bytes()
	if pngPalettedImage(src) != nil {
		t.Fatal("测试图颜色数应超过调色板容量")
	}

	result, err := (localImageCompressor{}).Compress(context.Background(), input, imageFormatPNG,
		imageCompressOptions{PNGLevel: 6, PNGLossy: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) >= len(input) {
		t.Fatalf("量化后应小于原图，实际 %d → %d", len(input), len(result.Data))
	}
	decoded, err := decodeCompressImage(result.Data, imageFormatPNG)
	if err != nil {
		t.Fatalf("量化结果无法解码：%v", err)
	}
	paletted, ok := decoded.(*image.Paletted)
	if !ok {
		t.Fatalf("量化结果应为索引色，实际 %T", decoded)
	}
	if len(paletted.Palette) > pngMaxPaletteColors {
		t.Fatalf("调色板不应超过 %d 色，实际 %d", pngMaxPaletteColors, len(paletted.Palette))
	}
	// 透明区必须还是透明，否则贴到页面上一整块黑。
	for y := 0; y < height; y += 7 {
		if got := color.NRGBAModel.Convert(paletted.At(10, y)).(color.NRGBA); got.A != 0 {
			t.Fatalf("透明区域被量化成不透明 (%d,%d)：%v", 10, y, got)
		}
	}
	if got := color.NRGBAModel.Convert(paletted.At(200, 100)).(color.NRGBA); got.A != 255 {
		t.Fatalf("不透明区域被量化成半透明：%v", got)
	}
}

// 关掉有损量化时，同样的图必须保持真彩色，不能偷偷量化。
func TestLocalImageCompressorKeepsTruecolorWhenLossyDisabled(t *testing.T) {
	input := testImageBytes(t, imageFormatPNG, 240, 160)
	result, err := (localImageCompressor{}).Compress(context.Background(), input, imageFormatPNG,
		imageCompressOptions{PNGLevel: 6, PNGLossy: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mustDecodePNG(t, result.Data).(*image.Paletted); ok {
		t.Fatal("有损量化关闭时不应输出索引色")
	}
}

func mustDecodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestLocalImageCompressorResizeOnlyShrinks(t *testing.T) {
	opts := imageCompressOptions{JPEGQuality: 80, WebPQuality: 80, PNGLevel: 6, MaxEdge: 40}
	input := testImageBytes(t, imageFormatPNG, 96, 64)
	result, err := (localImageCompressor{}).Compress(context.Background(), input, imageFormatPNG, opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Width != 40 || result.Height != 27 {
		t.Fatalf("等比例缩放应为 40×27，实际 %d×%d", result.Width, result.Height)
	}
	img, err := decodeCompressImage(result.Data, imageFormatPNG)
	if err != nil || img.Bounds().Dx() != 40 || img.Bounds().Dy() != 27 {
		t.Fatalf("输出尺寸不正确：%v, bounds=%v", err, img.Bounds())
	}

	if w, h := scaledSize(20, 10, 40); w != 20 || h != 10 {
		t.Fatalf("小图不应放大，实际 %d×%d", w, h)
	}
	if w, h := scaledSize(1, 1000, 10); w != 1 || h != 10 {
		t.Fatalf("极窄图短边至少为 1，实际 %d×%d", w, h)
	}
}

func TestLocalImageCompressorRejectsInvalidData(t *testing.T) {
	_, err := (localImageCompressor{}).Compress(context.Background(), []byte("not an image"), imageFormatPNG, compressOptionsFromSettings(defaultImageCompressSettings()))
	if err == nil {
		t.Fatal("坏图应返回错误")
	}
}

func TestImageFormatForPath(t *testing.T) {
	for path, want := range map[string]string{"a.JPG": imageFormatJPEG, "a.jpeg": imageFormatJPEG, "a.PNG": imageFormatPNG, "a.webp": imageFormatWebP} {
		if got, err := imageFormatForPath(path); err != nil || got != want {
			t.Errorf("%s: got %q, %v", path, got, err)
		}
	}
	if _, err := imageFormatForPath("a.gif"); err == nil {
		t.Fatal("GIF 不应进入当前压缩队列")
	}
}

// 队列缩略图必须真的缩小：直接把原图交给 ui.DecodeBitmap 会让每张图都留一份整图纹理。
func TestThumbnailFromBytesShrinks(t *testing.T) {
	for _, format := range []string{imageFormatPNG, imageFormatJPEG, imageFormatWebP} {
		t.Run(format, func(t *testing.T) {
			thumb, err := thumbnailFromBytes(testImageBytes(t, format, 400, 200), format)
			if err != nil {
				t.Fatal(err)
			}
			if thumb == nil {
				t.Fatal("缩略图不该为空")
			}
			if w, h := thumb.Size(); w != thumbnailMaxEdge || h != thumbnailMaxEdge/2 {
				t.Fatalf("缩略图尺寸应为 96×48，实际 %d×%d", w, h)
			}
		})
	}
}

// 小于缩略图上限的图片不放大。
func TestThumbnailFromBytesKeepsSmallImages(t *testing.T) {
	thumb, err := thumbnailFromBytes(testImageBytes(t, imageFormatPNG, 40, 30), imageFormatPNG)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := thumb.Size(); w != 40 || h != 30 {
		t.Fatalf("小图不该放大，实际 %d×%d", w, h)
	}
}
