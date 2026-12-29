package logo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image/color"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const svgNS = "http://www.w3.org/2000/svg"

// drawing are the elements an SVG keeps, which only draw; what is inside any other goes with it.
var drawing = set("svg g path rect circle ellipse line polyline polygon defs symbol use linearGradient radialGradient stop clipPath mask pattern " +
	"marker image text tspan style filter feBlend feColorMatrix feComponentTransfer feComposite feDropShadow feFlood feFuncA feFuncB feFuncG feFuncR " +
	"feGaussianBlur feMerge feMergeNode feMorphology feOffset")

// shapes are the elements that leave something on the page.
var shapes = set("path rect circle ellipse line polyline polygon use image text")

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

var (
	inlineImage = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=\s]+$`)
	urlOf       = regexp.MustCompile(`(?i)url\(\s*["']?\s*([^)"']*)`)
	cssRemote   = regexp.MustCompile(`(?i)@import|image-set|image\(|src\(|expression|\\|javascript:`)
	fontFace    = regexp.MustCompile(`(?is)@font-face\s*\{[^}]*\}`)
	darkMedia   = regexp.MustCompile(`(?is)@media[^{]*prefers-color-scheme\s*:\s*dark[^{]*\{(?:[^{}]*\{[^}]*\})*[^{}]*\}`)
	colorIn     = regexp.MustCompile(`(?i)(?:fill|stroke|stop-color|flood-color)\s*:\s*([^;}"']+)`)
)

// safeText says whether a value or a style reaches nothing outside the image.
func safeText(s string) bool {
	if cssRemote.MatchString(s) {
		return false
	}
	for _, m := range urlOf.FindAllStringSubmatch(s, -1) {
		if !strings.HasPrefix(strings.TrimSpace(m[1]), "#") {
			return false
		}
	}
	return true
}

// readSVG writes an SVG again with only what draws: no scripts, no handlers, no pages inside, no animations, and nothing
// that is loaded from anywhere else. Its dark version goes too, as its plate is what has it seen on a dark page.
func readSVG(data []byte) (Logo, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	var out bytes.Buffer
	l := Logo{Ext: "svg"}
	look := svgLook{}
	var open []string
	inStyle := false
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Logo{}, ErrType
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if len(open) == 0 {
				if name != "svg" || l.Width != 0 {
					return Logo{}, ErrType
				}
				view, w, h, ok := viewOf(t.Attr)
				if !ok {
					return Logo{}, ErrType
				}
				look.w, look.h, look.x, look.y = w, h, view[0], view[1]
				l.Width, l.Height = max(1, int(math.Round(w))), max(1, int(math.Round(h)))
				out.WriteString(`<svg xmlns="` + svgNS + `" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="` + numbers(view[:]...) + `"`)
			} else if t.Name.Space != "" && t.Name.Space != "svg" || !drawing[name] || name == "image" && !inline(t.Attr) {
				if err := skip(d); err != nil {
					return Logo{}, ErrType
				}
				continue
			} else {
				out.WriteString("<" + name)
			}
			attrs := safeAttrs(name, t.Attr, len(open) == 0)
			for _, a := range attrs {
				out.WriteString(" " + a.Name.Local + `="`)
				_ = xml.EscapeText(&out, []byte(a.Value))
				out.WriteString(`"`)
			}
			out.WriteString(">")
			look.see(name, attrs, open)
			open = append(open, name)
			inStyle = name == "style"
		case xml.EndElement:
			if len(open) == 0 {
				return Logo{}, ErrType
			}
			// The one that is open is what ends, whatever it is called.
			out.WriteString("</" + open[len(open)-1] + ">")
			open, inStyle = open[:len(open)-1], false
		case xml.CharData:
			text := string(t)
			if inStyle {
				if text = darkMedia.ReplaceAllString(fontFace.ReplaceAllString(text, ""), ""); !safeText(text) {
					continue
				}
				look.css(text)
			}
			if len(open) > 0 {
				_ = xml.EscapeText(&out, []byte(text))
			}
		}
	}
	if len(open) > 0 || l.Width == 0 {
		return Logo{}, ErrType
	}
	if look.shapes == 0 {
		return Logo{}, ErrEmpty
	}
	l.Data, l.Plate = out.Bytes(), look.plate()
	return l, nil
}

// inline says whether an image has its picture within: one of outside is not loaded, and shows nothing.
func inline(attrs []xml.Attr) bool {
	return slices.ContainsFunc(attrs, func(a xml.Attr) bool {
		return strings.EqualFold(a.Name.Local, "href") && inlineImage.MatchString(a.Value)
	})
}

// skip leaves out what is inside the element that just started.
func skip(d *xml.Decoder) error {
	for depth := 1; depth > 0; {
		tok, err := d.RawToken()
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}

// safeAttrs are the attributes an element keeps, with what they are called when written again.
func safeAttrs(name string, attrs []xml.Attr, root bool) (out []xml.Attr) {
	seen := map[string]bool{}
	for _, a := range attrs {
		key := a.Name.Local
		low := strings.ToLower(key)
		switch {
		case a.Name.Space == "xmlns" || key == "xmlns", strings.HasPrefix(low, "on"), !plainName.MatchString(key):
			continue
		case low == "href":
			local := strings.HasPrefix(strings.TrimSpace(a.Value), "#")
			if !local && !(name == "image" && inlineImage.MatchString(a.Value)) {
				continue
			}
			key = "href"
		case a.Name.Space != "", root && (low == "viewbox" || low == "width" || low == "height" || low == "x" || low == "y"):
			continue
		case !safeText(a.Value):
			continue
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, xml.Attr{Name: xml.Name{Local: key}, Value: a.Value})
		}
	}
	return out
}

var plainName = regexp.MustCompile(`^[A-Za-z][\w.-]*$`)

// viewOf is the room an SVG draws in, by its viewBox or, without one, by its width and height.
func viewOf(attrs []xml.Attr) (view [4]float64, w, h float64, ok bool) {
	get := func(name string) string {
		for _, a := range attrs {
			if a.Name.Space == "" && strings.EqualFold(a.Name.Local, name) {
				return a.Value
			}
		}
		return ""
	}
	if f := strings.FieldsFunc(get("viewBox"), func(r rune) bool { return r == ' ' || r == ',' || r == '\n' || r == '\t' }); len(f) == 4 {
		ok = true
		for i := range f {
			v, err := strconv.ParseFloat(f[i], 64)
			ok = ok && err == nil && math.Abs(v) < 1e6
			view[i] = v
		}
	}
	if !ok {
		view = [4]float64{0, 0, length(get("width")), length(get("height"))}
	}
	return view, view[2], view[3], view[2] > 0 && view[3] > 0
}

// length is a length in the units of the image, or in pixels, and 0 for any other.
func length(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	if err != nil || !(v < 1e6) {
		return 0
	}
	return v
}

func numbers(v ...float64) string {
	var out []string
	for _, n := range v {
		out = append(out, strconv.FormatFloat(n, 'f', -1, 64))
	}
	return strings.Join(out, " ")
}

// svgLook is what an SVG looks like, as far as its elements say.
type svgLook struct {
	x, y, w, h float64
	shapes     int
	// tile is the color of a first shape that fills the image, and square that it does to its corners.
	tile   *color.NRGBA
	square bool
	colors []color.NRGBA
}

func (s *svgLook) see(name string, attrs []xml.Attr, open []string) {
	get := map[string]string{}
	for _, a := range attrs {
		get[a.Name.Local] = a.Value
	}
	if css := get["style"]; css != "" {
		for _, part := range strings.Split(css, ";") {
			if k, v, ok := strings.Cut(part, ":"); ok {
				get[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	for _, k := range []string{"fill", "stroke", "stop-color", "flood-color"} {
		if c, ok := colorOf(get[k]); ok {
			s.colors = append(s.colors, c)
		}
	}
	if !shapes[name] {
		return
	}
	for _, o := range open {
		if o == "defs" || o == "clipPath" || o == "mask" || o == "symbol" || o == "pattern" || o == "marker" {
			return
		}
	}
	s.shapes++
	if s.shapes > 1 || get["transform"] != "" || get["opacity"] != "" || get["fill-opacity"] != "" || get["mask"] != "" || get["clip-path"] != "" {
		return
	}
	// A gradient is a color too, one that is known by its stops.
	c, ok := colorOf(get["fill"])
	if !ok && !strings.HasPrefix(get["fill"], "url(") {
		return
	}
	size := func(key string, whole float64) float64 {
		if get[key] == "100%" {
			return whole
		}
		return length(get[key])
	}
	switch name {
	case "rect":
		if size("width", s.w) < 0.96*s.w || size("height", s.h) < 0.96*s.h {
			return
		}
		s.square = length(get["rx"]) == 0 && length(get["ry"]) == 0 && size("width", s.w) >= s.w && size("height", s.h) >= s.h && ok
	case "circle":
		if length(get["r"]) < 0.47*min(s.w, s.h) {
			return
		}
	default:
		return
	}
	s.tile = &c
	if !ok {
		s.tile = &color.NRGBA{}
	}
}

func (s *svgLook) css(text string) {
	for _, m := range colorIn.FindAllStringSubmatch(text, -1) {
		if c, ok := colorOf(m[1]); ok {
			s.colors = append(s.colors, c)
		}
	}
}

// plate says what goes behind the image. A shape that says no color is black.
func (s *svgLook) plate() Plate {
	if len(s.colors) == 0 {
		return LightIn
	}
	lum, same := 0.0, true
	for _, c := range s.colors {
		lum += luminance(c)
		same = same && c == s.colors[0]
	}
	lum /= float64(len(s.colors))
	if s.tile == nil || s.shapes == 1 && same {
		return behind(lum, false)
	}
	if s.square {
		return None
	}
	if s.tile.A != 0 {
		lum = luminance(*s.tile)
	}
	return behind(lum, true)
}

var (
	hexColor = regexp.MustCompile(`^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	rgbColor = regexp.MustCompile(`^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)`)
	names    = map[string]color.NRGBA{"black": {A: 255}, "white": {255, 255, 255, 255}, "currentcolor": {A: 255}, "red": {255, 0, 0, 255},
		"green": {0, 128, 0, 255}, "blue": {0, 0, 255, 255}, "yellow": {255, 255, 0, 255}, "orange": {255, 165, 0, 255},
		"gray": {128, 128, 128, 255}, "grey": {128, 128, 128, 255}, "purple": {128, 0, 128, 255}}
)

func colorOf(s string) (color.NRGBA, bool) {
	s = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "!important")))
	if c, ok := names[s]; ok {
		return c, true
	}
	if m := rgbColor.FindStringSubmatch(s); m != nil {
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		return color.NRGBA{uint8(min(v[0], 255)), uint8(min(v[1], 255)), uint8(min(v[2], 255)), 255}, true
	}
	m := hexColor.FindStringSubmatch(s)
	if m == nil {
		return color.NRGBA{}, false
	}
	h := m[1]
	if len(h) < 6 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	v, _ := strconv.ParseUint(h[:6], 16, 32)
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, true
}

// mostDrawn is the most bytes of an SVG an agent draws: one of a few flat shapes takes far less.
const mostDrawn = 16 << 10

// ReadDrawn readies an SVG an agent drew, which has to be square, small and made of shapes alone.
func ReadDrawn(svg string) (Logo, error) {
	if len(svg) > mostDrawn {
		return Logo{}, ErrBig
	}
	if !strings.Contains(svg, "<svg") {
		return Logo{}, ErrType
	}
	l, err := readSVG([]byte(svg))
	if err != nil {
		return Logo{}, err
	}
	if l.Width != l.Height || bytes.Contains(l.Data, []byte("<text")) || bytes.Contains(l.Data, []byte("<image")) || bytes.Contains(l.Data, []byte("<filter")) {
		return Logo{}, ErrType
	}
	return l, nil
}
