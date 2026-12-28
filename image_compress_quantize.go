//go:build ignore

// 阶段 6 迁移前的副本，运行实现和测试由 toolbox-plugins 维护。
package main

import (
	"image"
	"image/color"
	"sort"
)

// pngMaxPaletteColors 与 PNG 8 位索引色的上限一致：调色板最多 256 项。
const pngMaxPaletteColors = 256

// quantColor 是直方图里的一档颜色：预乘 RGBA 打包成一个 uint32 当 map 键，
// weight 是这一档颜色在原图里占的像素数，切分调色板时用来加权。
type quantColor struct {
	rgba   uint32
	weight int64
}

// quantBox 是调色板里一档颜色负责的颜色范围（entries 的 [lo, hi) 区间）。
type quantBox struct {
	lo, hi  int
	channel int   // 取值范围最宽的通道，切分时按它排序
	width   int   // 该通道的取值范围
	weight  int64 // 区间内像素总数
}

// pngQuantizedImage 把图片量化成不超过 256 色的索引色图。
//
// 无损索引色只能压动「颜色本来就不超过 256 种」的图，而设计稿导出的切图常带渐变、阴影和
// 抗锯齿边缘，颜色数动辄上千，这时逐像素编码几乎压不动，用户看到的就是「减少 0%」。
// 量化到 256 色后索引数据大幅减少，通常还能再省一半以上，代价是画质有轻微损失——这和
// 小图云压缩、quick-upload-image（libimagequant + oxipng）做的是同一件事。纯 Go 没有
// 可用的 imagequant 绑定（CGo 版本会让 CI 的 CGO_ENABLED=0 与交叉编译 Windows 失效），
// 这里用中位切分自己实现，效果落在同一量级。
//
// 统计和取平均都在预乘 RGBA 上做：透明像素天然汇聚成 (0,0,0,0) 一档，量化后透明区域
// 不会被当成不透明黑，半透明边缘也能保留下来（imagequant 之外的 Go 量化库普遍在这里
// 把 alpha 抹平，会直接毁掉带透明背景的切图）。
func pngQuantizedImage(img image.Image) *image.Paletted {
	bounds := img.Bounds()
	counts := make(map[uint32]int64, 1024)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			counts[premultipliedKey(img.At(x, y))]++
		}
	}
	entries := make([]quantColor, 0, len(counts))
	for rgba, weight := range counts {
		entries = append(entries, quantColor{rgba: rgba, weight: weight})
	}
	if len(entries) == 0 {
		return nil
	}

	palette := quantizePalette(entries, pngMaxPaletteColors)
	out := image.NewPaletted(bounds, palette)
	index := make(map[uint32]uint8, len(entries))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			key := premultipliedKey(img.At(x, y))
			ci, ok := index[key]
			if !ok {
				ci = uint8(nearestPaletteIndex(palette, key))
				index[key] = ci
			}
			out.SetColorIndex(x, y, ci)
		}
	}
	return out
}

// premultipliedKey 把像素按预乘 RGBA 打包。alpha 为 0 时直接归零，
// 免得透明像素因残留的 RGB 值被拆成几十档「不同的黑」。
func premultipliedKey(c color.Color) uint32 {
	r, g, b, a := c.RGBA()
	if a == 0 {
		return 0
	}
	return uint32(r>>8)<<24 | uint32(g>>8)<<16 | uint32(b>>8)<<8 | uint32(a>>8)
}

func keyChannels(key uint32) (r, g, b, a uint8) {
	return uint8(key >> 24), uint8(key >> 16), uint8(key >> 8), uint8(key)
}

func channelValue(key uint32, channel int) uint8 {
	r, g, b, a := keyChannels(key)
	switch channel {
	case 0:
		return r
	case 1:
		return g
	case 2:
		return b
	}
	return a
}

// quantizePalette 用中位切分把直方图收敛到 maxColors 档：
// 每轮挑「最宽通道取值范围 × 像素数」最大的一档，按该通道排序后从像素中位数切开。
func quantizePalette(entries []quantColor, maxColors int) color.Palette {
	if len(entries) <= maxColors {
		palette := make(color.Palette, 0, len(entries))
		for _, entry := range entries {
			palette = append(palette, keyColor(entry.rgba))
		}
		return palette
	}

	boxes := []quantBox{measureBox(entries, 0, len(entries))}
	for len(boxes) < maxColors {
		best := -1
		var bestScore int64
		for i := range boxes {
			if boxes[i].hi-boxes[i].lo < 2 || boxes[i].width == 0 {
				continue
			}
			score := int64(boxes[i].width) * boxes[i].weight
			if best < 0 || score > bestScore {
				best, bestScore = i, score
			}
		}
		if best < 0 {
			break
		}
		box := boxes[best]
		cut := splitBox(entries, box)
		boxes[best] = measureBox(entries, box.lo, cut)
		boxes = append(boxes, measureBox(entries, cut, box.hi))
	}

	palette := make(color.Palette, 0, len(boxes))
	for _, box := range boxes {
		var sr, sg, sb, sa, total float64
		for i := box.lo; i < box.hi; i++ {
			r, g, b, a := keyChannels(entries[i].rgba)
			weight := float64(entries[i].weight)
			sr += float64(r) * weight
			sg += float64(g) * weight
			sb += float64(b) * weight
			sa += float64(a) * weight
			total += weight
		}
		if total == 0 {
			palette = append(palette, color.RGBA{})
			continue
		}
		palette = append(palette, color.RGBA{
			R: uint8(sr/total + 0.5),
			G: uint8(sg/total + 0.5),
			B: uint8(sb/total + 0.5),
			A: uint8(sa/total + 0.5),
		})
	}
	return palette
}

func keyColor(key uint32) color.RGBA {
	r, g, b, a := keyChannels(key)
	return color.RGBA{R: r, G: g, B: b, A: a}
}

// measureBox 统计区间内每个通道的范围，记下最宽的那个作为切分通道。
func measureBox(entries []quantColor, lo, hi int) quantBox {
	minimum := [4]uint8{255, 255, 255, 255}
	var maximum [4]uint8
	var weight int64
	for i := lo; i < hi; i++ {
		r, g, b, a := keyChannels(entries[i].rgba)
		values := [4]uint8{r, g, b, a}
		for c := 0; c < 4; c++ {
			if values[c] < minimum[c] {
				minimum[c] = values[c]
			}
			if values[c] > maximum[c] {
				maximum[c] = values[c]
			}
		}
		weight += entries[i].weight
	}
	channel, width := 0, 0
	for c := 0; c < 4; c++ {
		if d := int(maximum[c]) - int(minimum[c]); d > width {
			channel, width = c, d
		}
	}
	return quantBox{lo: lo, hi: hi, channel: channel, width: width, weight: weight}
}

// splitBox 按像素中位数把一档切开，返回新的分界点。
// 用像素数（而不是颜色档数）决定切点，避免少量大面积色块被一堆零散颜色挤掉。
func splitBox(entries []quantColor, box quantBox) int {
	channel := box.channel
	sort.Slice(entries[box.lo:box.hi], func(i, j int) bool {
		return channelValue(entries[box.lo+i].rgba, channel) < channelValue(entries[box.lo+j].rgba, channel)
	})
	half := box.weight / 2
	var sum int64
	cut := box.lo
	for i := box.lo; i < box.hi-1; i++ {
		sum += entries[i].weight
		if sum >= half {
			cut = i + 1
			break
		}
	}
	if cut <= box.lo || cut >= box.hi {
		cut = (box.lo + box.hi) / 2
	}
	return cut
}

// nearestPaletteIndex 在预乘 RGBA 上找欧氏距离最近的调色板项。
// 预乘空间里距离和「画出来看起来差多少」更接近，透明色也不会因为 RGB 值不同被误配。
func nearestPaletteIndex(palette color.Palette, key uint32) int {
	r, g, b, a := keyChannels(key)
	best, bestDistance := 0, -1
	for i, entry := range palette {
		pr, pg, pb, pa := entry.RGBA()
		dr := int32(r) - int32(pr>>8)
		dg := int32(g) - int32(pg>>8)
		db := int32(b) - int32(pb>>8)
		da := int32(a) - int32(pa>>8)
		distance := dr*dr + dg*dg + db*db + da*da
		if bestDistance < 0 || int(distance) < bestDistance {
			best, bestDistance = i, int(distance)
		}
	}
	return best
}
