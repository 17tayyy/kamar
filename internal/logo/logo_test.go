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
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestThePlateOfAnSVGIsForTheColorsItIsPaintedWith(t *testing.T) {
	const at = ` d="M2 2h20v20z"`
	for svg, want := range map[string]Plate{
		`<path fill="rgb(100%,100%,100%)"` + at + `/>`:                                                                               DarkIn,
		`<path fill="rgb(255 255 255 / 90%)"` + at + `/>`:                                                                            DarkIn,
		`<path fill="hsl(0, 0%, 100%)"` + at + `/>`:                                                                                  DarkIn,
		`<path fill="hsl(220deg 60% 15%)"` + at + `/>`:                                                                               LightIn,
		`<path fill="whitesmoke"` + at + `/>`:                                                                                        DarkIn,
		`<path fill="midnightblue"` + at + `/>`:                                                                                      LightIn,
		`<path fill="var(--fill-0, white)"` + at + `/>`:                                                                              DarkIn,
		`<g fill="#000"><path fill="#fff"` + at + `/></g>`:                                                                           DarkIn,
		`<g fill="#fff"><path` + at + `/></g>`:                                                                                       DarkIn,
		`<g fill="#fff" stroke="#000"><path fill="black" stroke="none"` + at + `/></g>`:                                              LightIn,
		`<g color="#fff"><path fill="currentColor"` + at + `/></g>`:                                                                  DarkIn,
		`<path fill="none"` + at + `/><path fill="#fff"` + at + `/>`:                                                                 DarkIn,
		`<path fill="none" stroke="#fff"` + at + `/>`:                                                                                DarkIn,
		`<path fill="#fff"` + at + `/><path fill="#000" opacity="0"` + at + `/>`:                                                     DarkIn,
		`<path class="a"` + at + `/><style>/* on dark */ .a { fill: #fff } .b { fill: #000 }</style>`:                                DarkIn,
		`<style>.a path { fill: #fff } #b { fill: #000 }</style><g class="a"><path` + at + `/></g>`:                                  DarkIn,
		`<defs><path id="a"` + at + `/></defs><use href="#a" fill="#fff"/>`:                                                          DarkIn,
		`<symbol id="a"><path fill="#fff"` + at + `/></symbol><use xlink:href="#a"/>`:                                                DarkIn,
		`<linearGradient id="a"><stop stop-color="#fff"/><stop stop-color="#eee"/></linearGradient><path fill="url(#a)"` + at + `/>`: DarkIn,
		`<g fill="#fff"><rect width="24" height="24" fill="#123"/><path` + at + `/></g>`:                                             None,
		`<g fill="#fff"><rect width="24" height="24" rx="5" fill="#123"/><path` + at + `/></g>`:                                      Light,
	} {
		if l, err := Read([]byte(`<svg viewBox="0 0 24 24">` + svg + `</svg>`)); err != nil || l.Plate != want {
			t.Errorf("%s: %q, %v, want %q", svg, l.Plate, err, want)
		}
	}
}

// The plate of an SVG is that of the same drawing as pixels: each color counts for what it takes, and an image inside too.
func TestThePlateOfAnSVGIsForWhatEachColorTakes(t *testing.T) {
	inside := func(img image.Image) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, img))
	}
	white, black := inside(disc(color.White)), inside(disc(color.Black))
	const bird = `<path fill="#fff" d="M4 20C2 8 10 2 16 3s8 9 4 17z"/>`
	const figma = `<rect width="24" height="24" fill="url(#p)"/><defs><pattern id="p" patternContentUnits="objectBoundingBox" width="1" height="1"><use xlink:href="#i" transform="scale(0.015625)"/></pattern><image id="i" width="64" height="64" xlink:href="`
	for name, c := range map[string]struct {
		svg  string
		want Plate
	}{
		"white, with two black details":     {bird + `<circle cx="10" cy="9" r="1"/><circle cx="15" cy="9" r="1"/>`, DarkIn},
		"black, with two white details":     {strings.Replace(bird, "#fff", "#000", 1) + `<g fill="#fff"><circle cx="10" cy="9" r="1"/><circle cx="15" cy="9" r="1"/></g>`, LightIn},
		"white over a black one it hides":   {strings.Replace(bird, "#fff", "#000", 1) + bird, DarkIn},
		"white, its details of the page":    {`<path fill="#fff" fill-rule="evenodd" d="M2 2h20v20H2zM8 8h8v8H8z"/><path d="M0 0h2v2H0z"/>`, DarkIn},
		"a white image inside":              {`<image width="24" height="24" href="` + white + `"/>`, DarkIn},
		"a black image inside":              {`<image width="24" height="24" href="` + black + `"/>`, LightIn},
		"a white image as a pattern":        {figma + white + `"/></defs>`, DarkIn},
		"a black image as a pattern":        {figma + black + `"/></defs>`, LightIn},
		"an image over a background":        {`<rect width="24" height="24" fill="#123"/><image width="24" height="24" href="` + white + `"/>`, None},
		"an image that cannot be read":      {`<image width="24" height="24" href="data:image/png;base64,AAAA"/>`, LightIn},
		"black outside of a white clip":     {`<clipPath id="c"><path d="M0 0h24v6H0z"/></clipPath><g clip-path="url(#c)"><path fill="#fff" d="M4 0h16v6H4z"/><path d="M0 7h24v17H0z"/></g>`, DarkIn},
		"black that a mask hides":           {`<mask id="m"><path fill="#fff" d="M0 0h24v6H0z"/></mask><g mask="url(#m)"><path fill="#fff" d="M4 0h16v6H4z"/><path d="M0 7h24v17H0z"/></g>`, DarkIn},
		"moved out of the page":             {`<g transform="translate(100 0) scale(4)"><path d="M0 0h24v24H0z"/></g>` + bird, DarkIn},
		"small, moved to fill it":           {`<g transform="scale(24)"><path fill="#123" d="M0 0h1v1H0z"/></g>` + bird, None},
		"written in white":                  {`<text x="2" y="1em" fill="#fff" font-size="20">Ab</text>`, DarkIn},
		"written over a rounded background": {`<rect width="24" height="24" rx="6" fill="#123"/><text x="50%" y="50%" text-anchor="middle" fill="#fff">K</text>`, Light},
		"arcs, with nothing between flags":  {`<path fill="#fff" d="M2 12a10 10 0 1120 0 10 10 0 01-20 0z"/><path d="M12 12h1v1z"/>`, DarkIn},
		"a white stroke over black dots":    {`<path fill="none" stroke="#fff" stroke-width="3" d="M3 12h18M12 3v18"/><circle cx="4" cy="4" r="1"/>`, DarkIn},
		"a view inside the view":            {`<svg x="0" y="0" width="24" height="24" viewBox="0 0 2 2"><path fill="#fff" d="M0 0h1.8v2H0z"/></svg><path d="M23 0h1v2z"/>`, DarkIn},
	} {
		if l, err := Read([]byte(`<svg viewBox="0 0 24 24">` + c.svg + `</svg>`)); err != nil || l.Plate != c.want {
			t.Errorf("%s: %q, %v, want %q", name, l.Plate, err, c.want)
		}
	}
}

// A clip is the shapes it has, whatever they are painted with, and a mask may go by how solid it is: as the programs that draw
// logos write them.
func TestThePlateOfAnSVGIsForWhatItsClipsAndMasksLetSee(t *testing.T) {
	const bird = `<path fill="#fff" d="M4 20C2 8 10 2 16 3s8 9 4 17z"/><circle cx="10" cy="9" r="1"/><circle cx="15" cy="9" r="1"/>`
	const tile = `<rect width="24" height="24" fill="#123"/><circle cx="12" cy="12" r="6" fill="#fff"/>`
	const corner = `<path fill="#fff" d="M4 0h16v6H4z"/><path d="M0 7h24v17H0z"/>`
	clip := func(in, rest string) string {
		return `<style>.n{fill:none}.c{clip-path:url(#c)}</style><clipPath id="c">` + in + `</clipPath><g class="c">` + rest + `</g>`
	}
	alpha := func(in, rest string) string {
		return `<mask id="m" style="mask-type:alpha" maskUnits="userSpaceOnUse" x="0" y="0" width="24" height="24">` + in + `</mask><g mask="url(#m)">` + rest + `</g>`
	}
	const whole, top = `<rect class="n" width="24" height="24"/>`, `d="M0 0h24v6H0z"`
	for name, c := range map[string]struct {
		svg  string
		want Plate
	}{
		"white, in a clip with no fill":             {clip(whole, bird), DarkIn},
		"one that fills it, in a clip with no fill": {clip(whole, tile), None},
		"through a clip with no fill":               {clip(`<path fill="none" `+top+`/>`, corner), DarkIn},
		"through one that is transparent":           {clip(`<path fill="transparent" opacity="0" fill-opacity="0" `+top+`/>`, corner), DarkIn},
		"through one of a use":                      {`<defs><path id="a" style="fill:none" ` + top + `/></defs>` + clip(`<use xlink:href="#a"/>`, corner), DarkIn},
		"through one whose stroke does not count":   {clip(`<path fill="none" stroke="#000" stroke-width="40" `+top+`/>`, corner), DarkIn},
		"white, in a black mask of alpha":           {alpha(`<path d="M0 0h24v24H0z"/>`, bird), DarkIn},
		"one that fills it, in a mask of alpha":     {alpha(`<path fill="#000" d="M0 0h24v24H0z"/>`, tile), None},
		"through a mask of alpha":                   {alpha(`<path fill="#D9D9D9" `+top+`/>`, corner), DarkIn},
		"through a mask that cannot be read":        {`<mask id="m"><path fill="oklch(1 0 0)" ` + top + `/></mask><g mask="url(#m)">` + corner + `</g>`, DarkIn},
		"all of it hidden":                          {`<mask id="m"/><g mask="url(#m)">` + bird + `</g>`, DarkIn},
	} {
		if l, err := Read([]byte(`<svg viewBox="0 0 24 24">` + c.svg + `</svg>`)); err != nil || l.Plate != c.want {
			t.Errorf("%s: %q, %v, want %q", name, l.Plate, err, c.want)
		}
	}
}

// What an SVG says to paint is as much as it wants, and what kamar does of it is not.
func TestAnSVGThatPaintsAGreatDealIsReadSoon(t *testing.T) {
	long := strings.Repeat("M0 0L24 24T9 9A1 2 3 0 1 5 5", 30000)
	var blank bytes.Buffer
	if err := png.Encode(&blank, image.NewPaletted(image.Rect(0, 0, mostSide, mostSide), color.Palette{color.White})); err != nil {
		t.Fatal(err)
	}
	big := `<image width="24" height="24" href="data:image/png;base64,` + base64.StdEncoding.EncodeToString(blank.Bytes()) + `"/>`
	for name, svg := range map[string]string{
		"a long path, many times": `<path id="a" stroke="red" d="` + long + `"/>` + strings.Repeat(`<use href="#a"/>`, 4000),
		"many images":             strings.Repeat(big, 20),
		"masks in masks":          `<mask id="m"><rect width="24" height="24" fill="#fff" mask="url(#m)"/></mask><rect width="24" height="24" mask="url(#m)"/>`,
		"patterns in patterns":    `<pattern id="p" width="1" height="1"><rect width="24" height="24" fill="url(#p)"/><rect width="24" height="24" fill="url(#p)"/></pattern><rect width="24" height="24" fill="url(#p)"/>`,
		"far, far away":           strings.Repeat(`<g transform="scale(1e6)">`, 60) + `<path d="M0 0h24v24z"/>` + strings.Repeat(`</g>`, 60) + `<path d="M1e999 0L-5 1e6z"/>`,
	} {
		began := time.Now()
		if _, err := Read([]byte(`<svg viewBox="0 0 24 24">` + svg + `</svg>`)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		took := time.Since(began)
		if t.Logf("%s: %v", name, took); took > 5*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}

// A small file that draws itself again and again, or whose styles are many, is read all the same, and soon.
func TestAnSVGThatRepeatsItselfIsReadSoon(t *testing.T) {
	var svg strings.Builder
	svg.WriteString(`<svg viewBox="0 0 24 24"><style>` + strings.Repeat(`.a .b .c { fill: #fff }`, 5000) + `</style><path id="u0" d="M2 2h20v20z"/>`)
	for i := range 40 {
		one := `<use href="#u` + strconv.Itoa(i) + `"/>`
		svg.WriteString(`<g id="u` + strconv.Itoa(i+1) + `">` + one + one + one + `</g>`)
	}
	svg.WriteString(`<g id="me"><use href="#me"/></g></svg>`)
	began := time.Now()
	if l, err := Read([]byte(svg.String())); err != nil || l.Plate != LightIn {
		t.Errorf("%q, %v", l.Plate, err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %v", took)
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

// A photo is wide as the camera keeps it, and tells how it was held: red is the side that was up.
func TestAPhotoIsKeptUpright(t *testing.T) {
	red, blue := color.NRGBA{220, 20, 20, 255}, color.NRGBA{20, 20, 220, 255}
	// For each way to hold it, what is red of the picture as it is kept: whether x or y is under the half.
	for turn, up := range map[int]func(x, y, w, h int) bool{
		1: func(_, y, _, h int) bool { return y < h/2 },
		3: func(_, y, _, h int) bool { return y >= h/2 },
		6: func(x, _, _, _ int) bool { return x < 300 },
		8: func(x, _, _, _ int) bool { return x >= 300 },
	} {
		img := image.NewNRGBA(image.Rect(0, 0, 600, 400))
		for y := range 400 {
			for x := range 600 {
				img.Set(x, y, blue)
				if up(x, y, 600, 400) {
					img.Set(x, y, red)
				}
			}
		}
		var jpg bytes.Buffer
		if err := jpeg.Encode(&jpg, img, nil); err != nil {
			t.Fatal(err)
		}
		exif := append([]byte("\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), byte(turn), 0, 0, 0, 0, 0, 0)
		l, err := Read(slices.Concat(jpg.Bytes()[:2], exif, jpg.Bytes()[2:]))
		if err != nil {
			t.Fatal(err)
		}
		got, err := png.Decode(bytes.NewReader(l.Data))
		if err != nil {
			t.Fatal(err)
		}
		b := got.Bounds()
		if tall := b.Dy() > b.Dx(); tall != (turn >= 5) || tall != (l.Height > l.Width) {
			t.Errorf("held as %d, it is %v, of %d by %d", turn, b, l.Width, l.Height)
		}
		top, _, _, _ := got.At(b.Dx()/2, b.Dy()/8).RGBA()
		foot, _, _, _ := got.At(b.Dx()/2, b.Dy()*7/8).RGBA()
		if top < 0xa000 || foot > 0x5000 {
			t.Errorf("held as %d, its top is not up", turn)
		}
	}
	for name, exif := range map[string]string{"cut": "\xff\xe1\x00\x0aExif\x00\x00MM", "far": "\xff\xe1\x00\x10Exif\x00\x00II\x2a\x00\xff\xff\xff\xff", "none": ""} {
		if turn := turnOf([]byte("\xff\xd8" + exif + "\xff\xda\x00\x02")); turn != 1 {
			t.Errorf("%s says %d", name, turn)
		}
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

// What is inside a style is read as one text: a comment does not split it, nor does an element.
func TestAStyleIsCheckedWhole(t *testing.T) {
	for _, css := range []string{
		`@imp<!-- -->ort 'https://evil.example/a.css';`,
		`<g/>@import 'https://evil.example/a.css';`,
		`<g>.a { fill: red }</g>.b { background: u<!-- -->rl(https://evil.example/a.png) }`,
		`@imp/**/ort 'https://evil.example/a.css';`,
		`@imp@font-face{}ort 'https://evil.example/a.css';`,
		`@imp<![CDATA[ort 'https://evil.example/a.css';]]>`,
	} {
		l, err := Read([]byte(`<svg viewBox="0 0 9 9"><style>` + css + `</style><path d="M0 0h9v9z"/></svg>`))
		if got := string(l.Data); err != nil || strings.Contains(got, "evil") || strings.Contains(got, "@import") || strings.Contains(got, "<g") {
			t.Errorf("%s is kept as %s, %v", css, got, err)
		}
	}
	l, err := Read([]byte(`<svg viewBox="0 0 9 9"><style>.a { fi<!-- -->ll: #fff }<g/> .b { fill: #000 }</style><path class="a" d="M0 0h9v9z"/></svg>`))
	if err != nil || !strings.Contains(string(l.Data), ".a { fill: #fff } .b { fill: #000 }") || l.Plate != DarkIn {
		t.Errorf("a style that reaches nothing is kept as %s, %q, %v", l.Data, l.Plate, err)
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

// Illustrator puts all it draws in a switch, after what only it reads, and a drawing may be a link.
func TestWhatIsInASwitchOrALinkIsKept(t *testing.T) {
	const mark = `<rect width="9" height="9" fill="#0891b2"/><circle cx="4" cy="4" r="2" fill="#fff"/>`
	for name, c := range map[string]struct{ in, want string }{
		"a switch": {`<switch><foreignObject requiredExtensions="&ns_ai;" x="0" y="0" width="1" height="1"><i:aipgfRef xlink:href="#adobe_illustrator_pgf"/></foreignObject><g i:extraneous="self">` + mark + `</g></switch>`,
			`<switch><g>` + mark + `</g></switch>`},
		"a link":           {`<a href="https://evil.example" xlink:href="javascript:alert(1)" target="_blank" onclick="alert(2)">` + mark + `</a>`, mark},
		"a link in a link": {`<a href="https://evil.example"><switch><a href="https://evil.example">` + mark + `</a></switch></a>`, mark},
		"what a link is painted with": {`<a href="https://evil.example" fill="#0891b2" transform="scale(3)"><path d="M0 0h3v3H0z"/><path fill="#fff" d="M1 1h1v1H1z"/></a>`,
			`<g fill="#0891b2" transform="scale(3)">`},
		"a link in a text": {`<rect width="9" height="9" fill="#0891b2"/><text y="8" fill="#fff"><a href="https://evil.example">A</a></text>`, `<tspan>A</tspan>`},
	} {
		l, err := Read([]byte(`<svg viewBox="0 0 9 9">` + c.in + `</svg>`))
		got := strings.NewReplacer("></rect>", "/>", "></circle>", "/>").Replace(string(l.Data))
		if err != nil || l.Plate != None || !strings.Contains(got, c.want) {
			t.Errorf("%s: %s, %q, %v", name, got, l.Plate, err)
		}
		for _, bad := range []string{"<a", "href=", "evil", "alert", "foreignObject", "aipgf"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s keeps %q: %s", name, bad, got)
			}
		}
	}
	for _, in := range []string{`<switch><foreignObject><p>x</p></foreignObject></switch>`, `<a href="https://evil.example"><script>alert(1)</script></a>`} {
		if _, err := Read([]byte(`<svg viewBox="0 0 9 9">` + in + `</svg>`)); !errors.Is(err, ErrEmpty) {
			t.Errorf("%s with nothing that draws is taken: %v", in, err)
		}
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
