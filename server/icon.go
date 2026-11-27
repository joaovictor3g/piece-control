package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// The logo, pre-rendered at each size (the small ones from the simplified 16px-grid variant).
//
//go:embed assets/icon-*.png
var iconAssets embed.FS

var iconSizes = []int{16, 24, 32, 48, 64, 256}

// iconICO builds a multi-size .ico (tray and .exe icon) from the embedded PNG renders. Sizes up to 64
// are stored as 32-bit bitmaps (what the tray's LoadImage handles best); 256 is stored as PNG, as
// Windows expects for large icons.
func iconICO() []byte {
	type entry struct {
		size int
		data []byte
	}
	var entries []entry
	for _, size := range iconSizes {
		raw, err := iconAssets.ReadFile(fmt.Sprintf("assets/icon-%d.png", size))
		if err != nil {
			continue
		}
		if size >= 256 {
			entries = append(entries, entry{size, raw})
			continue
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		entries = append(entries, entry{size, dibIcon(img, size)})
	}

	var buf bytes.Buffer
	w := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	// ICONDIR
	w(uint16(0))
	w(uint16(1))
	w(uint16(len(entries)))
	// ICONDIRENTRY for each image, then the image data
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0 // 0 means 256
		}
		buf.Write([]byte{dim, dim, 0, 0})
		w(uint16(1))
		w(uint16(32))
		w(uint32(len(e.data)))
		w(uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes()
}

// dibIcon encodes an image as an ICO bitmap entry: BITMAPINFOHEADER (double height: image + mask),
// 32-bit BGRA rows bottom-up, then an all-zero AND mask (transparency comes from the alpha channel).
func dibIcon(src image.Image, size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)

	pixels := make([]byte, 0, size*size*4)
	for y := size - 1; y >= 0; y-- {
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, y)
			pixels = append(pixels, c.B, c.G, c.R, c.A)
		}
	}
	maskRow := ((size + 31) / 32) * 4
	mask := make([]byte, maskRow*size)

	var buf bytes.Buffer
	w := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	w(uint32(40))
	w(int32(size))
	w(int32(size * 2))
	w(uint16(1))
	w(uint16(32))
	w(uint32(0))
	w(uint32(len(pixels) + len(mask)))
	w(int32(0))
	w(int32(0))
	w(uint32(0))
	w(uint32(0))
	buf.Write(pixels)
	buf.Write(mask)
	return buf.Bytes()
}
