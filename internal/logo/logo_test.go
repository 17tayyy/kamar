package logo

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func square(n int, at func(x, y int) color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			img.Set(x, y, at(x, y))
		}
	}
	return img
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// disc is a circle of one color over nothing, half as wide as its image.
func disc(c color.Color) image.Image {
	return square(64, func(x, y int) color.Color {
		if (x-32)*(x-32)+(y-32)*(y-32) < 16*16 {
			return c
		}
		return color.Transparent
	})
}

func TestWhatIsTransparentOrOfOneColorGetsAPlateItIsSeenOn(t *testing.T) {
	black, white := color.NRGBA{A: 255}, color.NRGBA{255, 255, 255, 255}
	halves := square(64, func(x, _ int) color.Color {
		if x < 32 {
			return color.NRGBA{200, 40, 40, 255}
		}
		return white
	})
	rounded := square(64, func(x, y int) color.Color {
		if (x < 6 || x > 57) && (y < 6 || y > 57) {
			return color.Transparent
		}
		if x > 20 && x < 44 && y > 20 && y < 44 {
			return color.NRGBA{240, 120, 40, 255}
		}
		return black
	})
	for name, c := range map[string]struct {
		data []byte
		want Plate
	}{
		"black, transparent":      {pngOf(t, disc(black)), LightIn},
		"white, transparent":      {pngOf(t, disc(white)), DarkIn},
		"all white":               {pngOf(t, square(32, func(int, int) color.Color { return white })), DarkIn},
		"all black":               {pngOf(t, square(32, func(int, int) color.Color { return black })), LightIn},
		"opaque, of two colors":   {pngOf(t, halves), None},
		"an app's icon":           {pngOf(t, rounded), Light},
		"black svg":               {[]byte(`<svg viewBox="0 0 24 24"><path d="M2 2h20v20z"/></svg>`), LightIn},
		"white svg":               {[]byte(`<svg viewBox="0 0 24 24"><path fill="#fff" d="M2 2h20v20z"/></svg>`), DarkIn},
		"svg over its background": {[]byte(`<svg viewBox="0 0 64 64"><rect width="64" height="64" fill="#123456"/><circle cx="32" cy="32" r="18" fill="white"/></svg>`), None},
		"svg over a rounded one":  {[]byte(`<svg viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#141414"/><circle cx="32" cy="32" r="18" fill="white"/></svg>`), Light},
	} {
		if l, err := Read(c.data); err != nil || l.Plate != c.want {
			t.Errorf("%s: %q, %v, want %q", name, l.Plate, err, c.want)
		}
	}
}

// webpDot is a WebP of a pixel, without loss.
const webpDot = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

// icoOf is an .ico with a bitmap of 32 bits, n wide, of one color.
func icoOf(n int, c color.NRGBA) []byte {
	var dib bytes.Buffer
	for _, v := range []any{uint32(40), int32(n), int32(2 * n), uint16(1), uint16(32), uint32(0), uint32(0), int32(0), int32(0), uint32(0), uint32(0)} {
		_ = binary.Write(&dib, binary.LittleEndian, v)
	}
	for range n * n {
		dib.Write([]byte{c.B, c.G, c.R, c.A})
	}
	dib.Write(make([]byte, (n+31)/32*4*n))
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, []uint16{0, 1, 1})
	out.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0})
	_ = binary.Write(&out, binary.LittleEndian, []uint32{uint32(dib.Len()), 22})
	out.Write(dib.Bytes())
	return out.Bytes()
}

func TestTheImagesTaken(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, square(900, func(x, y int) color.Color { return color.NRGBA{uint8(x), uint8(y), 90, 255} }), nil); err != nil {
		t.Fatal(err)
	}
	dot, _ := base64.StdEncoding.DecodeString(webpDot)
	for name, data := range map[string][]byte{"png": pngOf(t, disc(color.Black)), "jpg": jpg.Bytes(), "webp": dot, "ico": icoOf(16, color.NRGBA{20, 90, 200, 255})} {
		l, err := Read(data)
		if name == "webp" && errors.Is(err, ErrEmpty) {
			// The pixel is transparent: read, and with nothing to show.
			continue
		}
		if err != nil || l.Ext != "png" {
			t.Errorf("%s: %q, %v", name, l.Ext, err)
			continue
		}
		c, err := png.DecodeConfig(bytes.NewReader(l.Data))
		if err != nil || max(c.Width, c.Height) > side {
			t.Errorf("%s is kept %d by %d, %v", name, c.Width, c.Height, err)
		}
	}
	img, err := readICO(icoOf(16, color.NRGBA{20, 90, 200, 255}))
	if err != nil || img.At(3, 3) != (color.NRGBA{20, 90, 200, 255}) {
		t.Errorf("the .ico reads as %v, %v", img, err)
	}
	for name, data := range map[string]string{"text": "hello", "a page": "<html><body>hi</body></html>", "gif": "GIF89a......", "half a png": "\x89PNG\r\n\x1a\n....", "nothing": ""} {
		if _, err := Read([]byte(data)); !errors.Is(err, ErrType) {
			t.Errorf("%s is taken: %v", name, err)
		}
	}
	if _, err := Read(pngOf(t, image.NewNRGBA(image.Rect(0, 0, 5000, 1)))); !errors.Is(err, ErrBig) {
		t.Errorf("an image of 5000 pixels is read: %v", err)
	}
	if _, err := Read(pngOf(t, image.NewNRGBA(image.Rect(0, 0, 8, 8)))); !errors.Is(err, ErrEmpty) {
		t.Errorf("an image with nothing in it is taken: %v", err)
	}
}

const evil = `<?xml version="1.0"?>
<!DOCTYPE svg [<!ENTITY out SYSTEM "https://evil.example/x">]>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:h="http://www.w3.org/1999/xhtml" viewBox="0 0 10 10" onload="alert(1)">
  <script>alert(2)</script><script href="https://evil.example/a.js"/>
  <h:script>alert(3)</h:script>
  <style>@import url(https://evil.example/b.css); .a { fill: red }</style>
  <style>.b { fill: #00f; background: url("https://evil.example/c.png") }</style>
  <style>.c { fill: #0f0 }</style>
  <foreignObject><iframe xmlns="http://www.w3.org/1999/xhtml" src="https://evil.example/d"/></foreignObject>
  <image href="https://evil.example/e.png" width="5" height="5"/>
  <image xlink:href="//evil.example/f.png" width="5" height="5"/>
  <use href="https://evil.example/g.svg#x"/>
  <a href="javascript:alert(4)"><rect width="1" height="1"/></a>
  <set attributeName="href" to="javascript:alert(5)"/>
  <path class="c" onclick="alert(6)" style="fill:url(https://evil.example/h.svg#p)" fill="url(#mine)" d="M0 0h10v10z"/>
</svg>`

func TestAnSVGNeitherRunsNorLoadsAnything(t *testing.T) {
	l, err := Read([]byte(evil))
	if err != nil {
		t.Fatal(err)
	}
	got := string(l.Data)
	for _, bad := range []string{"script", "alert", "evil", "onload", "onclick", "foreignObject", "iframe", "javascript", "ENTITY", "@import", "<a", "<set"} {
		if strings.Contains(got, bad) {
			t.Errorf("it keeps %q: %s", bad, got)
		}
	}
	for _, good := range []string{`d="M0 0h10v10z"`, `fill="url(#mine)"`, ".c { fill: #0f0 }"} {
		if !strings.Contains(got, good) {
			t.Errorf("it lost %q: %s", good, got)
		}
	}

	// Opened in a tab of its own, the browser is told to run and load nothing either.
	dir := t.TempDir()
	id, err := Save(dir, Mine, l)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if !Serve(w, httptest.NewRequest(http.MethodGet, "/api/logos/"+id, nil), dir, id) {
		t.Fatalf("%s is not served", id)
	}
	h := w.Header()
	if h.Get("Content-Type") != "image/svg+xml" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("served as %v", h)
	}
	if p := h.Get("Content-Security-Policy"); !strings.Contains(p, "default-src 'none'") || !strings.HasSuffix(p, "sandbox") || strings.Contains(p, "script") {
		t.Errorf("its policy is %q", p)
	}
	for _, id := range []string{"../kamar.yaml", "mine-0000000000000000-none.svg", ".", "", id + ".bak"} {
		if Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/logos/x", nil), dir, id) {
			t.Errorf("%q is served", id)
		}
	}
}

func TestAnImageOfOutsideIsNoShape(t *testing.T) {
	const outside = `<image href="https://evil.example/a.png" width="9" height="9"/>`
	l, err := Read([]byte(`<svg viewBox="0 0 9 9">` + outside + `<rect width="9" height="9" fill="#0891b2"/><circle cx="4" cy="4" r="2" fill="#fff"/></svg>`))
	if err != nil || l.Plate != None || strings.Contains(string(l.Data), "<image") {
		t.Errorf("%s, %q, %v", l.Data, l.Plate, err)
	}
	if _, err := Read([]byte(`<svg viewBox="0 0 9 9">` + outside + `</svg>`)); !errors.Is(err, ErrEmpty) {
		t.Errorf("one with nothing else is taken: %v", err)
	}
}

func TestTheDarkVersionOfAnSVGGoes(t *testing.T) {
	l, err := Read([]byte(`<svg viewBox="0 0 9 9"><style>path { fill: #000 } @media (prefers-color-scheme: dark) { path { fill: #fff } }</style><path d="M0 0h9v9z"/></svg>`))
	if err != nil || strings.Contains(string(l.Data), "#fff") || !strings.Contains(string(l.Data), "#000") || l.Plate != LightIn {
		t.Errorf("%s, %q, %v", l.Data, l.Plate, err)
	}
}

func TestWhatAnAgentDrawsIsSquareAndMadeOfShapes(t *testing.T) {
	good := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#0a7"/><circle cx="32" cy="32" r="20" fill="#fff"/></svg>`
	if l, err := ReadDrawn(good); err != nil || l.Plate != None {
		t.Errorf("%q, %v", l.Plate, err)
	}
	for name, svg := range map[string]string{
		"long":  strings.Replace(good, "0 0 64 64", "0 0 128 64", 1),
		"text":  strings.Replace(good, "</svg>", "<text>K</text></svg>", 1),
		"words": "Here is your logo",
		"heavy": strings.Replace(good, "</svg>", strings.Repeat(`<rect width="1" height="1"/>`, 1000)+"</svg>", 1),
	} {
		if _, err := ReadDrawn(svg); err == nil {
			t.Errorf("a drawing that is %s is taken", name)
		}
	}
}
