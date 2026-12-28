// genicon 生成 downloader 的 256x256 icon.png：蓝色背景 + 白色向下箭头（下载
// 符号）。不依赖第三方库（image/draw 标准库），mkapp.sh 打包时调用：
//
//	go run tools/genicon.go <out.png>
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

const iconSize = 256

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "用法: go run tools/genicon.go <out.png>")
		os.Exit(1)
	}
	out := os.Args[1]

	bg := color.RGBA{R: 0x1f, G: 0x6f, B: 0xd8, A: 0xff} // 纯色背景（蓝）
	fg := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff} // 下载箭头（白）

	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			img.Set(x, y, bg)
		}
	}

	drawDownloadArrow(img, fg)

	f, err := os.Create(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "创建文件失败:", err)
		os.Exit(1)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fmt.Fprintln(os.Stderr, "编码 PNG 失败:", err)
		os.Exit(1)
	}
	fmt.Println("已生成:", out)
}

// drawDownloadArrow 画一个极简下载图标：竖直箭杆 + 三角箭头 + 底部托盘横线。
func drawDownloadArrow(img *image.RGBA, fg color.RGBA) {
	cx := iconSize / 2

	// 箭杆：竖直矩形。
	fillRect(img, cx-16, 56, cx+16, 144, fg)

	// 箭头：三角形（逐行收窄）。
	triTop, triBottom := 120, 192
	halfWidthAtTop := 56
	for y := triTop; y <= triBottom; y++ {
		progress := float64(y-triTop) / float64(triBottom-triTop)
		halfWidth := int(float64(halfWidthAtTop) * (1 - progress))
		fillRect(img, cx-halfWidth, y, cx+halfWidth, y+1, fg)
	}

	// 底部托盘：粗横线，代表下载落地的存储。
	fillRect(img, 48, 208, 208, 224, fg)
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.Set(x, y, c)
		}
	}
}
