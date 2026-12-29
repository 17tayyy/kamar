package logo

import (
	"bytes"
	"encoding/binary"
	"image"
)

// turnOf is how a JPG says a camera was held when it took it, from 1, upright, to 8, as Exif numbers it. It is 1 when it
// says nothing kamar can read.
func turnOf(jpg []byte) int {
	for at := 2; at+4 <= len(jpg) && jpg[at] == 0xff; {
		kind, size := jpg[at+1], int(binary.BigEndian.Uint16(jpg[at+2:]))
		if kind == 0xda || size < 2 || at+2+size > len(jpg) {
			break
		}
		if part := jpg[at+4 : at+2+size]; kind == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return turnIn(part[6:])
		}
		at += 2 + size
	}
	return 1
}

// turnIn looks for the orientation in the first directory of the TIFF that Exif is.
func turnIn(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	first := int64(order.Uint32(tiff[4:]))
	if first+2 > int64(len(tiff)) {
		return 1
	}
	dir := tiff[first:]
	for i := range int(order.Uint16(dir)) {
		at := 2 + 12*i
		if at+12 > len(dir) {
			break
		}
		if order.Uint16(dir[at:]) == 0x0112 {
			if turn := int(order.Uint16(dir[at+8:])); turn >= 1 && turn <= 8 {
				return turn
			}
			break
		}
	}
	return 1
}

// upright is an image turned as Exif says, for it to be seen as whoever took it did.
func upright(img image.Image, turn int) image.Image {
	if turn <= 1 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	size := image.Rect(0, 0, w, h)
	if turn >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewNRGBA(size)
	for y := range size.Dy() {
		for x := range size.Dx() {
			var fx, fy int
			switch turn {
			case 2:
				fx, fy = w-1-x, y
			case 3:
				fx, fy = w-1-x, h-1-y
			case 4:
				fx, fy = x, h-1-y
			case 5:
				fx, fy = y, x
			case 6:
				fx, fy = y, h-1-x
			case 7:
				fx, fy = w-1-y, h-1-x
			case 8:
				fx, fy = w-1-y, x
			}
			out.Set(x, y, img.At(b.Min.X+fx, b.Min.Y+fy))
		}
	}
	return out
}
