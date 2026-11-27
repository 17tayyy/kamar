package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"math"
	"strings"
	"testing"
)

func TestCoverageIsExact(t *testing.T) {
	// A square from 0.5 to 2.5 covers half of each edge pixel and a quarter of each corner one.
	sq := [][]point{{{0.5, 0.5}, {2.5, 0.5}, {2.5, 2.5}, {0.5, 2.5}}}
	got := coverage(sq, 3, func(p point) point { return p })
	want := []float64{0.25, 0.5, 0.25, 0.5, 1, 0.5, 0.25, 0.5, 0.25}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("pixel %d: coverage %v, want %v (all %v)", i, got[i], want[i], got)
		}
	}
}

func TestParsePath(t *testing.T) {
	polys, err := parsePath("M26 32 44 12h-10.5L26 21z")
	if err != nil {
		t.Fatal(err)
	}
	want := []point{{26, 32}, {44, 12}, {33.5, 12}, {26, 21}}
	if len(polys) != 1 || len(polys[0]) != len(want) {
		t.Fatalf("got %v, want %v", polys, want)
	}
	for i, p := range want {
		if polys[0][i] != p {
			t.Fatalf("got %v, want %v", polys[0], want)
		}
	}
	if _, err := parsePath("M0 0 C1 1 2 2 3 3z"); err == nil {
		t.Fatal("a curve should be refused, not drawn wrong")
	}
}

func TestParsePathArc(t *testing.T) {
	polys, err := parsePath("M10 55V31a22 22 0 0 1 44 0V55z")
	if err != nil {
		t.Fatal(err)
	}
	top := point{32, 100}
	for _, p := range polys[0] {
		if p.y < top.y {
			top = p
		}
		if r := math.Hypot(p.x-32, p.y-31); p.y < 31 && math.Abs(r-22) > 1e-9 {
			t.Fatalf("%v is %v from the centre, want 22", p, r)
		}
	}
	if math.Abs(top.x-32) > 1e-9 || math.Abs(top.y-9) > 1e-9 {
		t.Fatalf("the arc peaks at %v, want it over the top of the centre, at 32 9", top)
	}
}

func TestGenerateIsStableAndComplete(t *testing.T) {
	a, err := generate("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := generate("../..")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range a {
		if !bytes.Equal(data, b[name]) {
			t.Errorf("%s differs between two runs", name)
		}
		if !strings.HasSuffix(name, ".png") {
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, _, _, corner := img.At(0, 0).RGBA()
		square := strings.Contains(name, "maskable") || strings.Contains(name, "apple-touch")
		if square != (corner == 0xffff) {
			t.Errorf("%s: corner alpha %#x", name, corner)
		}
	}

	icoFile := a["app/icon.ico"]
	if n := binary.LittleEndian.Uint16(icoFile[4:]); n != 6 {
		t.Errorf("icon.ico has %d images, want 6", n)
	}
	icnsFile := a["app/icon.icns"]
	if string(icnsFile[:4]) != "icns" || int(binary.BigEndian.Uint32(icnsFile[4:])) != len(icnsFile) {
		t.Errorf("icon.icns has a bad header")
	}
}

func TestNoSeamUnderTheGlyph(t *testing.T) {
	ic, err := parseSVG(strings.NewReader(`<svg viewBox="0 0 64 64"><rect width="64" height="64" fill="#141413"/>` +
		`<path d="M10 55V31H54V55z" fill="#f2efe8"/><path d="M27 55V36H37V55z" fill="#141413"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, px := range []int{16, 32, 180, 192, 512} {
		for _, v := range []variant{{}, {bleed: true}, {bleed: true, scale: maskable}} {
			img := render(ic, px, v)
			for y := px * 40 / 64; y < px; y++ {
				if c := img.NRGBAAt(px/2, y); c.R != 0x14 || c.G != 0x14 || c.B != 0x13 {
					t.Fatalf("%d px %+v: %v at %d,%d, want the background", px, v, c, px/2, y)
				}
			}
		}
	}
}

func TestVersionInfo(t *testing.T) {
	v := versionInfo("Kamar")
	if int(binary.LittleEndian.Uint16(v)) != len(v) || len(v) != 316 {
		t.Fatalf("VS_VERSIONINFO is %d bytes and says %d, want 316", len(v), binary.LittleEndian.Uint16(v))
	}
}
