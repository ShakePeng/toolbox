//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
)

type localImageCompressor struct{}

// pngCompressionLevel 把界面上的 0–6 级别映射到 Go 标准库的三档压缩：
// 标准库只有最快/默认/最优三档，级别数字是为了让用户能表达“更偏速度还是更偏体积”。
func pngCompressionLevel(level int) png.CompressionLevel {
	switch {
	case level <= 1:
		return png.BestSpeed
	case level >= 5:
		return png.BestCompression
	default:
		return png.DefaultCompression
	}
}

func (localImageCompressor) Compress(ctx context.Context, input []byte, format string, opts imageCompressOptions) (imageCompressResult, error) {
	if err := ctx.Err(); err != nil {
		return imageCompressResult{}, err
	}
	img, err := decodeCompressImage(input, format)
	if err != nil {
		return imageCompressResult{}, err
	}
	bounds := img.Bounds()
	width, height := scaledSize(bounds.Dx(), bounds.Dy(), opts.MaxEdge)
	resized := width != bounds.Dx() || height != bounds.Dy()
	if resized {
		output := image.NewNRGBA(image.Rect(0, 0, width, height))
		xdraw.CatmullRom.Scale(output, output.Bounds(), img, bounds, xdraw.Over, nil)
		img = output
	}
	if err := ctx.Err(); err != nil {
		return imageCompressResult{}, err
	}

	data, err := encodeCompressedImage(img, format, opts)
	if err != nil {
		return imageCompressResult{}, err
	}
	// 选定级别压不动时（低级别几乎必然比原图大）再试一次最高级别：
	// 用户的预期是「变小」，而不是「按我选的级别变小」，多花的编码时间只发生在本来就没压动的情况下。
	if !resized && len(data) >= len(input) && format == imageFormatPNG && opts.PNGLevel < 5 {
		if best, err := encodeCompressedImage(img, format, imageCompressOptions{PNGLevel: 6}); err == nil {
			data = best
		}
	}
	// 没有缩放时，重新编码变大就没有意义，保留原图也避免覆盖操作反而增大文件。
	if !resized && len(data) >= len(input) {
		data = input
	}
	return imageCompressResult{Data: data, Width: width, Height: height, KeyIndex: -1}, nil
}

// encodeCompressedImage 按格式编码，PNG 会额外尝试索引色版本并取更小的那份。
func encodeCompressedImage(img image.Image, format string, opts imageCompressOptions) ([]byte, error) {
	var out bytes.Buffer
	switch format {
	case imageFormatJPEG:
		err := jpeg.Encode(&out, img, &jpeg.Options{Quality: opts.JPEGQuality})
		if err != nil {
			return nil, fmt.Errorf("编码图片失败：%w", err)
		}
		return out.Bytes(), nil
	case imageFormatWebP:
		err := webp.Encode(&out, img, webp.Options{Quality: opts.WebPQuality, Method: 4})
		if err != nil {
			return nil, fmt.Errorf("编码图片失败：%w", err)
		}
		return out.Bytes(), nil
	case imageFormatPNG:
		level := pngCompressionLevel(opts.PNGLevel)
		direct, err := encodePNGImage(img, level)
		if err != nil {
			return nil, fmt.Errorf("编码图片失败：%w", err)
		}
		// 界面切图、图标这类平色 PNG 转成 8 位索引色后体积通常能再掉一半以上，
		// 而且像素完全一致；调色板放不下（照片）时再按开关走有损量化。
		indexed := pngPalettedImage(img)
		if indexed == nil && opts.PNGLossy {
			indexed = pngQuantizedImage(img)
		}
		if indexed != nil {
			// 索引色每像素只有 1 字节，最高级别压同样数据只要几毫秒（实测 14 张切图共 50ms），
			// 沿用用户挑的低级别会白亏 15% 左右的体积，所以这里固定用最高压缩。
			if data, err := encodePNGImage(indexed, png.BestCompression); err == nil && len(data) < len(direct) {
				direct = data
			}
		}
		return direct, nil
	default:
		return nil, fmt.Errorf("不支持的图片格式：%s", format)
	}
}

func encodePNGImage(img image.Image, level png.CompressionLevel) ([]byte, error) {
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: level}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// pngPalettedImage 在颜色数不超过 256 时把图片转成索引色，颜色数更多时返回 nil。
// 直接用 At() 返回的原始 color 值做调色板条目，不经过 RGBA 换算，颜色才能逐像素保持原样；
// 颜色数一旦超过 256 立刻放弃，避免为每张照片白遍历一遍像素。
func pngPalettedImage(img image.Image) *image.Paletted {
	bounds := img.Bounds()
	index := make(map[color.Color]uint8, 256)
	palette := make(color.Palette, 0, 256)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := img.At(x, y)
			if _, ok := index[c]; ok {
				continue
			}
			if len(palette) >= 256 {
				return nil
			}
			index[c] = uint8(len(palette))
			palette = append(palette, c)
		}
	}
	out := image.NewPaletted(bounds, palette)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			out.SetColorIndex(x, y, index[img.At(x, y)])
		}
	}
	return out
}

func decodeCompressImage(data []byte, format string) (image.Image, error) {
	var (
		img image.Image
		err error
	)
	switch format {
	case imageFormatJPEG:
		img, err = jpeg.Decode(bytes.NewReader(data))
	case imageFormatPNG:
		img, err = png.Decode(bytes.NewReader(data))
	case imageFormatWebP:
		img, err = webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
	default:
		return nil, fmt.Errorf("不支持的图片格式：%s", format)
	}
	if err != nil {
		return nil, fmt.Errorf("读取图片失败：%w", err)
	}
	return img, nil
}
