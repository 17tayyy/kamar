package logo

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

// readICO reads the largest of the images of an .ico, which are PNGs or bitmaps without their header.
func readICO(data []byte) (image.Image, error) {
	if len(data) < 6 {
		return nil, ErrType
	}
	var best []byte
	most, bits := 0, 0
	for i := range int(binary.LittleEndian.Uint16(data[4:])) {
		at := 6 + 16*i
		if at+16 > len(data) {
			break
		}
		e := data[at : at+16]
		w, depth := int(e[0]), int(binary.LittleEndian.Uint16(e[6:]))
		if w == 0 {
			w = 256
		}
		size, off := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if off+size > uint64(len(data)) || w < most || w == most && depth <= bits {
			continue
		}
		most, bits, best = w, depth, data[off:off+size]
	}
	if best == nil {
		return nil, ErrType
	}
	if bytes.HasPrefix(best, []byte("\x89PNG")) {
		return decode(best, func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) },
			func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) })
	}
	return readDIB(best)
}

// readDIB reads the bitmap of an icon: its rows from the last to the first, and then a mask with a bit for each pixel that
// is not there, which one of 32 bits says with its own alpha.
func readDIB(b []byte) (image.Image, error) {
	if len(b) < 40 {
		return nil, ErrType
	}
	head := int(binary.LittleEndian.Uint32(b))
	w, h := int(int32(binary.LittleEndian.Uint32(b[4:]))), int(int32(binary.LittleEndian.Uint32(b[8:])))/2
	bits, how := int(binary.LittleEndian.Uint16(b[14:])), binary.LittleEndian.Uint32(b[16:])
	if head < 40 || head > len(b) || w <= 0 || h <= 0 || w > mostSide || h > mostSide || how != 0 {
		return nil, ErrType
	}
	var palette []byte
	at := head
	switch bits {
	case 1, 4, 8:
		n := int(binary.LittleEndian.Uint32(b[32:]))
		if n <= 0 || n > 1<<bits {
			n = 1 << bits
		}
		if at+4*n > len(b) {
			return nil, ErrType
		}
		palette, at = b[at:at+4*n], at+4*n
	case 24, 32:
	default:
		return nil, ErrType
	}
	row, maskRow := (w*bits+31)/32*4, (w+31)/32*4
	if at+row*h > len(b) {
		return nil, ErrType
	}
	pixels, mask := b[at:at+row*h], b[at+row*h:]
	img, alpha := image.NewNRGBA(image.Rect(0, 0, w, h)), false
	for y := range h {
		line := pixels[row*(h-1-y):]
		for x := range w {
			c := color.NRGBA{A: 0xff}
			switch bits {
			case 24, 32:
				p := line[x*bits/8:]
				c.B, c.G, c.R = p[0], p[1], p[2]
				if bits == 32 {
					c.A = p[3]
					alpha = alpha || c.A != 0
				}
			default:
				i := int(line[x*bits/8]) >> (8 - bits - x*bits%8) & (1<<bits - 1)
				if 4*i+3 > len(palette) {
					return nil, ErrType
				}
				c.B, c.G, c.R = palette[4*i], palette[4*i+1], palette[4*i+2]
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if !alpha {
		for y := range h {
			for x := range w {
				at := maskRow*(h-1-y) + x/8
				i := img.PixOffset(x, y) + 3
				img.Pix[i] = 0xff
				if at < len(mask) && mask[at]&(0x80>>(x%8)) != 0 {
					img.Pix[i] = 0
				}
			}
		}
	}
	return img, nil
}
