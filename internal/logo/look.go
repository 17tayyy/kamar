package logo

import (
	"image/color"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// node is an element an SVG keeps. What it shows is known once all of it is read, as a style may come after a shape.
type node struct {
	name  string
	attrs map[string]string
	up    *node
	in    []*node
}

// svgLook is what an SVG looks like, by the colors its shapes are painted with.
type svgLook struct {
	x, y, w, h float64
	ids        map[string]*node
	rules      []rule
	steps      int

	shapes int
	colors []color.NRGBA
	// mixed says a shape has several colors by itself, as those of a gradient.
	mixed bool
	// tile is the color of a first shape that fills the image, and square that it does to its corners.
	tile   *color.NRGBA
	square bool
}

// What is read of an SVG to know its look: a small file may draw the same a great many times.
const (
	mostSteps = 5000
	mostDeep  = 200
	mostRules = 500
)

// paint is what an element has from those it is in.
type paint struct {
	fill, stroke, color string
	// moved says it is moved or seen through, and so that its size does not say what it fills.
	moved bool
}

// unseen are the elements whose inside is not drawn where it is.
var unseen = set("defs symbol clipPath mask pattern marker linearGradient radialGradient filter")

func (l *svgLook) see(root *node) {
	l.walk(root, paint{fill: "black", stroke: "none", color: "black"}, 0, false)
}

func (l *svgLook) walk(n *node, p paint, deep int, used bool) {
	if l.steps++; l.steps > mostSteps || deep > mostDeep {
		return
	}
	own := l.own(n)
	if own["display"] == "none" || own["visibility"] == "hidden" || part(own["opacity"]) < 0.1 {
		return
	}
	p.moved = p.moved || n.up != nil && n.name == "svg" || own["transform"] != "" || part(own["opacity"]) < 1
	p.color = heir(own["color"], p.color, p.color)
	p.fill, p.stroke = heir(own["fill"], p.fill, p.color), heir(own["stroke"], p.stroke, p.color)
	switch {
	case unseen[n.name] && !(used && n.name == "symbol"):
		return
	case n.name == "use":
		if to := l.ids[strings.TrimPrefix(n.attrs["href"], "#")]; to != nil {
			p.moved = true
			l.walk(to, p, deep+1, true)
		}
		return
	case n.name == "text" && len(n.in) > 0:
		// Its parts are what is written.
	case shapes[n.name]:
		l.shape(n, own, p)
	}
	for _, c := range n.in {
		l.walk(c, p, deep+1, false)
	}
}

// own is what an element says of itself: its attributes, then the rules that are for it, and then its style.
func (l *svgLook) own(n *node) map[string]string {
	own := maps.Clone(n.attrs)
	for _, r := range l.rules {
		if r.of(n) {
			maps.Copy(own, r.sets)
		}
	}
	maps.Copy(own, declared(n.attrs["style"]))
	return own
}

// heir is the value of a color that goes from an element to those in it.
func heir(own, was, current string) string {
	switch strings.ToLower(own) {
	case "", "inherit", "unset":
		return was
	case "currentcolor":
		return current
	}
	return own
}

// part is how much of something shows, from 0 to 1: all of it when nothing says.
func part(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil {
		return 1
	}
	if strings.HasSuffix(s, "%") {
		v /= 100
	}
	return v
}

func (l *svgLook) shape(n *node, own map[string]string, p paint) {
	fill, filled := l.painted(p.fill)
	if n.name == "line" || n.name == "image" || part(own["fill-opacity"]) < 0.1 {
		fill, filled = nil, false
	}
	stroke, stroked := l.painted(p.stroke)
	if own["stroke-width"] == "0" || part(own["stroke-opacity"]) < 0.1 || n.name == "image" {
		stroke, stroked = nil, false
	}
	if !filled && !stroked && n.name != "image" {
		return
	}
	l.shapes++
	l.colors = append(l.colors, append(fill, stroke...)...)
	if l.shapes > 1 || !filled || p.moved || own["mask"] != "" || own["clip-path"] != "" || part(own["fill-opacity"]) < 1 {
		return
	}
	size := func(key string, whole float64) float64 {
		if own[key] == "100%" {
			return whole
		}
		return length(own[key])
	}
	solid := !strings.HasPrefix(p.fill, "url(")
	switch n.name {
	case "rect":
		if size("width", l.w) < 0.96*l.w || size("height", l.h) < 0.96*l.h ||
			math.Abs(length(own["x"])-l.x) > 0.04*l.w || math.Abs(length(own["y"])-l.y) > 0.04*l.h {
			return
		}
		l.square = length(own["rx"]) == 0 && length(own["ry"]) == 0 && size("width", l.w) >= l.w && size("height", l.h) >= l.h && solid
	case "circle":
		if length(own["r"]) < 0.47*min(l.w, l.h) {
			return
		}
	default:
		return
	}
	l.tile = &color.NRGBA{}
	if len(fill) > 0 {
		l.tile = &fill[0]
	}
}

// painted is the color a fill or a stroke is seen with, one at most, and whether it paints: a color kamar cannot read does,
// and is none.
func (l *svgLook) painted(s string) ([]color.NRGBA, bool) {
	if m := fallback.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if m := urlOf.FindStringSubmatch(s); m != nil {
		stops := l.stops(l.ids[strings.TrimPrefix(strings.TrimSpace(m[1]), "#")], 0)
		if len(stops) == 0 {
			return nil, true
		}
		var r, g, b int
		for _, c := range stops {
			r, g, b = r+int(c.R), g+int(c.G), b+int(c.B)
			l.mixed = l.mixed || c != stops[0]
		}
		k := len(stops)
		return []color.NRGBA{{uint8(r / k), uint8(g / k), uint8(b / k), 255}}, true
	}
	if s = strings.ToLower(s); s == "none" || s == "transparent" {
		return nil, false
	}
	c, ok := colorOf(s)
	if !ok {
		return nil, true
	}
	if c.A < 0x20 {
		return nil, false
	}
	c.A = 255
	return []color.NRGBA{c}, true
}

// stops are the colors of a gradient, which may have them from another.
func (l *svgLook) stops(n *node, deep int) (out []color.NRGBA) {
	if n == nil || deep > 8 {
		return nil
	}
	for _, s := range n.in {
		if l.steps++; s.name != "stop" || l.steps > mostSteps {
			continue
		}
		own := l.own(s)
		c, ok := colorOf(heir(own["stop-color"], "black", heir(own["color"], "black", "black")))
		if ok && c.A >= 0x20 && part(own["stop-opacity"]) >= 0.1 {
			c.A = 255
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return l.stops(l.ids[strings.TrimPrefix(n.attrs["href"], "#")], deep+1)
	}
	return out
}

// plate says what goes behind the image. One whose colors kamar cannot read is taken for a black one.
func (l *svgLook) plate() Plate {
	if len(l.colors) == 0 {
		return LightIn
	}
	lum, same := 0.0, !l.mixed
	for _, c := range l.colors {
		lum += luminance(c)
		same = same && c == l.colors[0]
	}
	lum /= float64(len(l.colors))
	if l.tile == nil || same {
		return behind(lum, false)
	}
	if l.square {
		return None
	}
	if l.tile.A != 0 {
		lum = luminance(*l.tile)
	}
	return behind(lum, true)
}

// rule is a rule of a style with one selector: the elements it is for, from the outer one in.
type rule struct {
	path   []compound
	weight int
	sets   map[string]string
}

type compound struct {
	tag, id string
	classes []string
}

var (
	cssNote  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssRule  = regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	cssWord  = regexp.MustCompile(`^([A-Za-z][\w-]*|\*)?((?:[.#][\w-]+)*)$`)
	cssName  = regexp.MustCompile(`[.#][\w-]+`)
	fallback = regexp.MustCompile(`(?i)^var\([^,]*,\s*(.+)\)$`)
)

// css takes the rules of a style. Those whose selector is not of tags, classes and ids are left out.
func (l *svgLook) css(text string) {
	for _, m := range cssRule.FindAllStringSubmatch(text, -1) {
		sets := declared(m[2])
		for one := range strings.SplitSeq(m[1], ",") {
			r := rule{sets: sets}
			for _, w := range strings.Fields(strings.ReplaceAll(one, ">", " ")) {
				p := cssWord.FindStringSubmatch(w)
				if p == nil {
					r.path = nil
					break
				}
				var c compound
				if p[1] != "" && p[1] != "*" {
					c.tag = p[1]
					r.weight++
				}
				for _, name := range cssName.FindAllString(p[2], -1) {
					if name[0] == '#' {
						c.id = name[1:]
						r.weight += 10000
					} else {
						c.classes = append(c.classes, name[1:])
						r.weight += 100
					}
				}
				r.path = append(r.path, c)
			}
			if len(r.path) > 0 && len(l.rules) < mostRules {
				l.rules = append(l.rules, r)
			}
		}
	}
	slices.SortStableFunc(l.rules, func(a, b rule) int { return a.weight - b.weight })
}

func (r rule) of(n *node) bool {
	last := len(r.path) - 1
	if !r.path[last].of(n) {
		return false
	}
	for last--; last >= 0; last-- {
		for n = n.up; n != nil && !r.path[last].of(n); n = n.up {
		}
		if n == nil {
			return false
		}
	}
	return true
}

func (c compound) of(n *node) bool {
	if c.tag != "" && c.tag != n.name || c.id != "" && c.id != n.attrs["id"] {
		return false
	}
	if len(c.classes) == 0 {
		return true
	}
	has := strings.Fields(n.attrs["class"])
	return !slices.ContainsFunc(c.classes, func(k string) bool { return !slices.Contains(has, k) })
}

// declared are the declarations of a style, such as fill: #fff; stroke: none.
func declared(css string) map[string]string {
	out := map[string]string{}
	for part := range strings.SplitSeq(css, ";") {
		if k, v, ok := strings.Cut(part, ":"); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
		}
	}
	return out
}

var (
	hexColor  = regexp.MustCompile(`^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	funcColor = regexp.MustCompile(`^(rgb|hsl)a?\(([^()]*)\)$`)
)

// colorOf reads a color as CSS writes it: by its name, in hexadecimal, or with rgb() or hsl(), of numbers or percentages.
func colorOf(s string) (color.NRGBA, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if c, ok := colornames.Map[s]; ok {
		return color.NRGBA(c), true
	}
	if s == "rebeccapurple" {
		return color.NRGBA{0x66, 0x33, 0x99, 255}, true
	}
	if m := hexColor.FindStringSubmatch(s); m != nil {
		h := m[1]
		if len(h) < 6 {
			var long strings.Builder
			for _, r := range h {
				long.WriteString(strings.Repeat(string(r), 2))
			}
			h = long.String()
		}
		if len(h) == 6 {
			h += "ff"
		}
		v, _ := strconv.ParseUint(h, 16, 32)
		return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, true
	}
	m := funcColor.FindStringSubmatch(s)
	if m == nil {
		return color.NRGBA{}, false
	}
	f := strings.FieldsFunc(m[2], func(r rune) bool { return r == ',' || r == '/' || r == ' ' || r == '\t' || r == '\n' })
	if len(f) != 3 && len(f) != 4 {
		return color.NRGBA{}, false
	}
	var v [3]float64
	for i := range v {
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(f[i], "%"), "deg"), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return color.NRGBA{}, false
		}
		if v[i] = n; m[1] == "rgb" && strings.HasSuffix(f[i], "%") {
			v[i] = n * 2.55
		}
	}
	if m[1] == "hsl" {
		v = ofHSL(v[0], v[1]/100, v[2]/100)
	}
	byteOf := func(v float64) uint8 { return uint8(math.Round(min(max(v, 0), 255))) }
	c := color.NRGBA{byteOf(v[0]), byteOf(v[1]), byteOf(v[2]), 255}
	if len(f) == 4 {
		c.A = byteOf(part(f[3]) * 255)
	}
	return c, true
}

// ofHSL is a color by its hue, in degrees, its saturation and its lightness, from 0 to 1.
func ofHSL(h, s, l float64) (rgb [3]float64) {
	s, l = min(max(s, 0), 1), min(max(l, 0), 1)
	for i, n := range []float64{0, 8, 4} {
		k := math.Mod(math.Mod(n+h/30, 12)+12, 12)
		rgb[i] = 255 * (l - s*min(l, 1-l)*max(-1, min(k-3, 9-k, 1)))
	}
	return rgb
}
