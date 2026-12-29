package logo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const svgNS = "http://www.w3.org/2000/svg"

// drawing are the elements an SVG keeps, which only draw; what is inside any other goes with it.
var drawing = set("svg g switch path rect circle ellipse line polyline polygon defs symbol use linearGradient radialGradient stop clipPath mask pattern " +
	"marker image text tspan style filter feBlend feColorMatrix feComponentTransfer feComposite feDropShadow feFlood feFuncA feFuncB feFuncG feFuncR " +
	"feGaussianBlur feMerge feMergeNode feMorphology feOffset")

// shapes are the elements that leave something on the page.
var shapes = set("path rect circle ellipse line polyline polygon image text tspan")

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
	look := svgLook{ids: map[string]*node{}}
	var root, at *node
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
			top := at == nil
			if name == "a" && !top {
				// What is in a link draws as it does out of it.
				if name = "g"; at.name == "text" || at.name == "tspan" {
					name = "tspan"
				}
			}
			if top {
				if name != "svg" || root != nil {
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
			} else if name == "style" {
				css, err := styleIn(d, t.Attr)
				if err != nil {
					return Logo{}, ErrType
				}
				if css != "" {
					out.WriteString("<style>")
					_ = xml.EscapeText(&out, []byte(css))
					out.WriteString("</style>")
					look.css(css)
				}
				continue
			} else {
				out.WriteString("<" + name)
			}
			n := &node{name: name, attrs: map[string]string{}, up: at}
			for _, a := range safeAttrs(name, t.Attr, top) {
				out.WriteString(" " + a.Name.Local + `="`)
				_ = xml.EscapeText(&out, []byte(a.Value))
				out.WriteString(`"`)
				n.attrs[a.Name.Local] = a.Value
			}
			out.WriteString(">")
			if id := n.attrs["id"]; id != "" && look.ids[id] == nil {
				look.ids[id] = n
			}
			if top {
				root = n
			} else {
				at.in = append(at.in, n)
			}
			at = n
		case xml.EndElement:
			if at == nil {
				return Logo{}, ErrType
			}
			// The one that is open is what ends, whatever it is called.
			out.WriteString("</" + at.name + ">")
			at = at.up
		case xml.CharData:
			if at != nil {
				_ = xml.EscapeText(&out, t)
				if len(at.text) < mostText && (at.name == "text" || at.name == "tspan") {
					at.text += string(t[:min(len(t), mostText)])
				}
			}
		}
	}
	if at != nil || root == nil {
		return Logo{}, ErrType
	}
	look.see(root)
	if look.shapes == 0 {
		return Logo{}, ErrEmpty
	}
	l.Data, l.Plate = out.Bytes(), look.plate()
	return l, nil
}

// styleIn is the text of the style that just started, up to its end, or nothing when it reaches out of the image or is of the
// dark version. It is checked whole, as a comment splits its text, and as it is kept: with no comments nor elements inside.
func styleIn(d *xml.Decoder, attrs []xml.Attr) (string, error) {
	var in strings.Builder
	for {
		tok, err := d.RawToken()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if err := skip(d); err != nil {
				return "", err
			}
		case xml.CharData:
			in.Write(t)
		case xml.EndElement:
			css := in.String()
			for _, gone := range []*regexp.Regexp{cssNote, fontFace, darkMedia} {
				css = gone.ReplaceAllString(css, "")
			}
			dark := slices.ContainsFunc(attrs, func(a xml.Attr) bool { return a.Name.Local == "media" && strings.Contains(a.Value, "dark") })
			if dark || !safeText(css) || strings.TrimSpace(css) == "" {
				return "", nil
			}
			return css, nil
		}
	}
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
