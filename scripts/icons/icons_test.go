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

func TestVersionInfo(t *testing.T) {
	v := versionInfo("Kamar")
	if int(binary.LittleEndian.Uint16(v)) != len(v) || len(v) != 316 {
		t.Fatalf("VS_VERSIONINFO is %d bytes and says %d, want 316", len(v), binary.LittleEndian.Uint16(v))
	}
}
