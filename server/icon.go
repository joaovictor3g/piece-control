package main

import (
	"bytes"
	"encoding/binary"
	"math"
)

// iconICO desenha o ícone (quadrado arredondado roxo com um "play") e devolve um .ico 32x32.
// Gerado em código para o projeto não precisar de arquivos binários.
func iconICO() []byte {
	const size, ss = 32, 4 // ss = supersampling para bordas suaves
	pixels := make([]byte, 0, size*size*4)

	inRoundRect := func(x, y float64) bool {
		const r = 8.0
		dx := math.Max(math.Max(r-x, 0), x-(size-r))
		dy := math.Max(math.Max(r-y, 0), y-(size-r))
		return dx*dx+dy*dy <= r*r
	}
	ax, ay, bx, by, cx, cy := 12.5, 9.75, 12.5, 22.25, 24.0, 16.0
	sign := func(px, py, x1, y1, x2, y2 float64) float64 { return (px-x2)*(y1-y2) - (x1-x2)*(py-y2) }
	inTriangle := func(x, y float64) bool {
		d1, d2, d3 := sign(x, y, ax, ay, bx, by), sign(x, y, bx, by, cx, cy), sign(x, y, cx, cy, ax, ay)
		neg := d1 < 0 || d2 < 0 || d3 < 0
		pos := d1 > 0 || d2 > 0 || d3 > 0
		return !(neg && pos)
	}

	// Linhas de baixo para cima, como o formato DIB exige; canais em BGRA.
	for row := size - 1; row >= 0; row-- {
		for col := 0; col < size; col++ {
			var cover, tri float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(col) + (float64(sx)+0.5)/ss
					y := float64(row) + (float64(sy)+0.5)/ss
					if inRoundRect(x, y) {
						cover++
						if inTriangle(x, y) {
							tri++
						}
					}
				}
			}
			if cover == 0 {
				pixels = append(pixels, 0, 0, 0, 0)
				continue
			}
			t := (float64(col) + float64(row)) / (2 * size) // gradiente diagonal #8b7dff → #5b4be0
			r := 0x8b + (0x5b-0x8b)*t
			g := 0x7d + (0x4b-0x7d)*t
			b := 0xff + (0xe0-0xff)*t
			w := tri / cover
			mix := func(c float64) byte { return byte(c + (255-c)*w) }
			pixels = append(pixels, mix(b), mix(g), mix(r), byte(255*cover/(ss*ss)))
		}
	}

	andMask := make([]byte, size*4) // 1 bit por pixel, linhas alinhadas em 32 bits; zerado = usa o alfa
	imgSize := 40 + len(pixels) + len(andMask)

	var buf bytes.Buffer
	w := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	// ICONDIR
	w(uint16(0))
	w(uint16(1))
	w(uint16(1))
	// ICONDIRENTRY
	buf.Write([]byte{size, size, 0, 0})
	w(uint16(1))
	w(uint16(32))
	w(uint32(imgSize))
	w(uint32(6 + 16))
	// BITMAPINFOHEADER (altura dobrada: imagem + máscara)
	w(uint32(40))
	w(int32(size))
	w(int32(size * 2))
	w(uint16(1))
	w(uint16(32))
	w(uint32(0))
	w(uint32(len(pixels) + len(andMask)))
	w(int32(0))
	w(int32(0))
	w(uint32(0))
	w(uint32(0))
	buf.Write(pixels)
	buf.Write(andMask)
	return buf.Bytes()
}
