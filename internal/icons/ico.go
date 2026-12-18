package icons

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sort"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// decodeICO декодирует ICO и возвращает самый крупный значок, который удалось
// декодировать. Картинки внутри ICO бывают в виде PNG или BMP (DIB).
func decodeICO(data []byte) (image.Image, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:]) != 0 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, errors.New("не ICO")
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if len(data) < 6+16*count {
		return nil, errors.New("каталог ICO обрезан")
	}
	type entry struct {
		w, h, bits int
		size, off  int
	}
	entries := make([]entry, 0, count)
	for i := 0; i < count; i++ {
		p := 6 + i*16
		w, h := int(data[p]), int(data[p+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		e := entry{
			w:    w,
			h:    h,
			bits: int(binary.LittleEndian.Uint16(data[p+6:])),
			size: int(binary.LittleEndian.Uint32(data[p+8:])),
			off:  int(binary.LittleEndian.Uint32(data[p+12:])),
		}
		if e.size <= 0 || e.off < 0 || e.off+e.size > len(data) {
			continue
		}
		entries = append(entries, e)
	}
	// Сначала самые крупные; при равном размере — с большей глубиной цвета.
	sort.SliceStable(entries, func(i, j int) bool {
		ai, aj := entries[i].w*entries[i].h, entries[j].w*entries[j].h
		if ai != aj {
			return ai > aj
		}
		return entries[i].bits > entries[j].bits
	})
	var firstErr error
	for _, e := range entries {
		img, err := decodeICOEntry(data[e.off : e.off+e.size])
		if err == nil {
			return img, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("нет картинок")
	}
	return nil, firstErr
}

// decodeICOEntry декодирует одну картинку ICO: PNG или BMP (DIB).
func decodeICOEntry(b []byte) (image.Image, error) {
	if len(b) >= 8 && bytes.Equal(b[:8], pngSignature) {
		return png.Decode(bytes.NewReader(b))
	}
	if len(b) < 40 {
		return nil, errors.New("BMP в ICO слишком короткий")
	}
	headerSize := int(binary.LittleEndian.Uint32(b[0:]))
	if headerSize < 40 || headerSize > len(b) {
		return nil, errors.New("неверный размер BITMAPINFOHEADER")
	}
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h2 := int(int32(binary.LittleEndian.Uint32(b[8:])))
	bits := int(binary.LittleEndian.Uint16(b[14:]))
	compression := binary.LittleEndian.Uint32(b[16:])
	colorsUsed := int(binary.LittleEndian.Uint32(b[32:]))
	if w <= 0 || w > 1024 || h2 < 2 || h2 > 2048 || compression != 0 {
		return nil, errors.New("неподдерживаемый формат BMP")
	}
	// В ICO высота DIB вдвое больше: сверху XOR-картинка, под ней AND-маска.
	h := h2 / 2

	pos := headerSize
	var palette []byte
	if bits <= 8 {
		n := colorsUsed
		if n == 0 {
			n = 1 << bits
		}
		if pos+n*4 > len(b) {
			return nil, errors.New("палитра обрезана")
		}
		palette = b[pos : pos+n*4]
		pos += n * 4
	}
	rowSize := ((w*bits + 31) / 32) * 4
	if pos+rowSize*h > len(b) {
		return nil, errors.New("пиксели значка обрезаны")
	}
	xor := b[pos : pos+rowSize*h]
	pos += rowSize * h
	maskRow := ((w + 31) / 32) * 4
	hasMask := pos+maskRow*h <= len(b)
	var mask []byte
	if hasMask {
		mask = b[pos : pos+maskRow*h]
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := 0; y < h; y++ {
		row := xor[(h-1-y)*rowSize:] // строки DIB хранятся снизу вверх
		for x := 0; x < w; x++ {
			var r, g, bl, a uint8
			switch bits {
			case 32:
				o := x * 4
				bl, g, r, a = row[o], row[o+1], row[o+2], row[o+3]
				if a != 0 {
					anyAlpha = true
				}
			case 24:
				o := x * 3
				bl, g, r, a = row[o], row[o+1], row[o+2], 255
			case 16:
				v := binary.LittleEndian.Uint16(row[x*2:])
				r = uint8((v>>10)&31) * 255 / 31
				g = uint8((v>>5)&31) * 255 / 31
				bl = uint8(v&31) * 255 / 31
				a = 255
			case 8:
				r, g, bl, a = paletteColor(palette, int(row[x]))
			case 4:
				idx := int(row[x/2])
				if x%2 == 1 {
					idx &= 0x0F
				} else {
					idx >>= 4
				}
				r, g, bl, a = paletteColor(palette, idx)
			case 1:
				idx := int(row[x/8]>>(7-uint(x%8))) & 1
				r, g, bl, a = paletteColor(palette, idx)
			default:
				return nil, fmt.Errorf("глубина цвета %d не поддерживается", bits)
			}
			o := img.PixOffset(x, y)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, bl, a
		}
	}

	// Прозрачность: у 32-битных картинок с альфа-каналом берём альфу из
	// пикселей, у остальных (и у 32-битных без альфы) — из AND-маски
	// (бит 1 = прозрачный пиксель).
	if bits != 32 || !anyAlpha {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				transparent := hasMask && maskBit(mask, maskRow, h-1-y, x)
				o := img.PixOffset(x, y)
				if transparent {
					img.Pix[o+3] = 0
				} else {
					img.Pix[o+3] = 255
				}
			}
		}
	}
	return img, nil
}

// paletteColor возвращает цвет записи палитры BGRA (альфа всегда 255).
func paletteColor(palette []byte, idx int) (r, g, b, a uint8) {
	if idx*4+2 >= len(palette) {
		return 0, 0, 0, 255
	}
	o := idx * 4
	return palette[o+2], palette[o+1], palette[o], 255
}

// maskBit возвращает бит AND-маски для пикселя (x, y).
func maskBit(mask []byte, maskRow, y, x int) bool {
	return mask[y*maskRow+x/8]&(0x80>>uint(x%8)) != 0
}
