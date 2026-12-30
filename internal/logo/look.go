package logo

import (
	"cmp"
	"image"
	"image/color"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/colornames"
)

// node is an element an SVG keeps. What it shows is known once all of it is read, as a style may come after a shape.
type node struct {
	name  string
	attrs map[string]string
	up    *node
	in    []*node
	// text is what a text says, or how it starts.
	text string
}

// svgLook is what an SVG looks like, by the points it paints.
type svgLook struct {
	x, y, w, h float64
	ids        map[string]*node
	rules      []rule
	images     map[*node]image.Image

	dots []dot
	// shapes is how many leave something, and seen the colors they have.
	shapes int
	seen   []color.NRGBA
	// cut says it has clips or masks, and whole that it is painted without them, as with them nothing of it is seen.
	cut, whole bool
	// steps, work and pixels are how much was read of it, painted, and read of the images inside.
	steps, work, pixels int
}

// What is read of an SVG to know its look: a small file may draw the same a great many times.
const (
	mostSteps = 5000
	mostDeep  = 200
	mostRules = 500
	mostText  = 100
)

// paint is what an element has from those it is in, and where it is.
type paint struct {
	fill, stroke, color                     string
	alpha, fillAlpha, strokeAlpha, wide     float64
	fillRule, clipRule, cap, anchor, middle string
	font                                    float64
	// at is where a text goes on, view how big the room is that a percentage is of, and use the one a use gives.
	at        point
	view, use [2]float64
	m         matrix
	// clip is how much is seen of each point, all of it when nil, and clips says a clip is what is painted: it is its shapes,
	// whatever they are painted with.
	clip  []float64
	clips bool
}

// bare is the paint of what has none of its own, moved by m.
func bare(m matrix, view [2]float64) paint {
	return paint{fill: "black", stroke: "none", color: "black", alpha: 1, fillAlpha: 1, strokeAlpha: 1, wide: 1, font: 16, view: view, m: m}
}

// inherit has in the paint what an element says for itself and for those in it.
func (p *paint) inherit(own map[string]string) {
	p.color = heir(own["color"], p.color, p.color)
	p.fill, p.stroke = heir(own["fill"], p.fill, p.color), heir(own["stroke"], p.stroke, p.color)
	for key, to := range map[string]*float64{"fill-opacity": &p.fillAlpha, "stroke-opacity": &p.strokeAlpha} {
		if own[key] != "" {
			*to = part(own[key])
		}
	}
	for key, to := range map[string]*string{"fill-rule": &p.fillRule, "clip-rule": &p.clipRule, "stroke-linecap": &p.cap, "text-anchor": &p.anchor, "dominant-baseline": &p.middle} {
		*to = heir(own[key], *to, *to)
	}
	if size := p.length(own["font-size"], p.font); size > 0 {
		p.font = size
	}
	if own["stroke-width"] != "" {
		p.wide = p.length(own["stroke-width"], (p.view[0]+p.view[1])/2)
	}
}

// length is a length in the units of the image, whose percentages are of whole, and 0 for one that cannot be read.
func (p paint) length(s string, whole float64) float64 {
	s, k := strings.TrimSpace(s), 1.0
	for unit, of := range map[string]float64{"%": whole / 100, "rem": 16, "em": p.font, "pt": 4.0 / 3} {
		if cut, ok := strings.CutSuffix(s, unit); ok && !(unit == "em" && strings.HasSuffix(s, "rem")) {
			s, k = cut, of
			break
		}
	}
	return length(s) * k
}

// unseen are the elements whose inside is not drawn where it is.
var unseen = set("defs symbol clipPath mask pattern marker linearGradient radialGradient filter")

func (l *svgLook) see(root *node) {
	l.images = map[*node]image.Image{}
	l.dots = make([]dot, grid*grid)
	all := bare(matrix{grid / l.w, 0, 0, grid / l.h, -l.x * grid / l.w, -l.y * grid / l.h}, [2]float64{l.w, l.h})
	l.walk(root, all, 0, false)
	if l.cut && !slices.ContainsFunc(l.dots, func(d dot) bool { return d.a >= 0.25 }) {
		// A logo is there to be seen: kamar does not read well what hides all of it.
		l.whole, l.steps = true, 0
		l.walk(root, all, 0, false)
	}
}

func (l *svgLook) walk(n *node, p paint, deep int, used bool) {
	if l.steps++; l.steps > mostSteps || deep > mostDeep || unseen[n.name] && !(used && n.name == "symbol") {
		return
	}
	own := l.own(n)
	if p.clips {
		delete(own, "opacity")
		delete(own, "mask")
	}
	if own["display"] == "none" || own["visibility"] == "hidden" || part(own["opacity"]) < 0.1 {
		return
	}
	p.m = p.m.then(movedBy(own["transform"]))
	p.inherit(own)
	p.alpha *= part(own["opacity"])
	if to := l.ref(own["clip-path"]); to != nil && to.name == "clipPath" && to.attrs["clipPathUnits"] != "objectBoundingBox" {
		p.clip = l.stencil(to, p.m.then(movedBy(to.attrs["transform"])), p, deep)
	}
	if to := l.ref(own["mask"]); to != nil && to.name == "mask" && to.attrs["maskContentUnits"] != "objectBoundingBox" {
		p.clip = l.stencil(to, p.m, p, deep)
	}
	at := point{p.length(own["x"], p.view[0]), p.length(own["y"], p.view[1])}
	size := [2]float64{p.length(cmp.Or(own["width"], "100%"), p.view[0]), p.length(cmp.Or(own["height"], "100%"), p.view[1])}
	switch {
	case n.name == "symbol" || n.name == "svg" && n.up != nil:
		if used && p.use != [2]float64{} {
			size = p.use
		}
		p.m = p.m.then(matrix{1, 0, 0, 1, at.x, at.y})
		if view := numbersIn(n.attrs["viewBox"]); len(view) == 4 {
			p.m, p.view = p.m.then(into([4]float64(view), [4]float64{0, 0, size[0], size[1]})), [2]float64{view[2], view[3]}
		}
	case n.name == "use":
		if to := l.ids[strings.TrimPrefix(n.attrs["href"], "#")]; to != nil {
			p.m, p.use = p.m.then(matrix{1, 0, 0, 1, at.x, at.y}), size
			l.walk(to, p, deep+1, true)
		}
		return
	case n.name == "text" || n.name == "tspan":
		if own["x"] != "" || n.name == "text" {
			p.at.x = at.x
		}
		if own["y"] != "" || n.name == "text" {
			p.at.y = at.y
		}
		p.at = point{p.at.x + p.length(own["dx"], p.view[0]), p.at.y + p.length(own["dy"], p.view[1])}
		l.shape(n, own, p, deep)
	case shapes[n.name]:
		l.shape(n, own, p, deep)
	}
	for _, c := range n.in {
		l.walk(c, p, deep+1, false)
	}
}

// ref is the element a url(#id) names.
func (l *svgLook) ref(s string) *node {
	if m := urlOf.FindStringSubmatch(s); m != nil {
		return l.ids[strings.TrimPrefix(strings.TrimSpace(m[1]), "#")]
	}
	return nil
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

func (l *svgLook) shape(n *node, own map[string]string, p paint, deep int) {
	if p.clips {
		if n.name == "image" {
			return
		}
		p.fill, p.stroke, p.fillAlpha, p.fillRule = "black", "none", 1, p.clipRule
	}
	if n.name == "image" {
		l.shapes++
		l.picture(n, own, p)
		return
	}
	fill, filled := l.painted(p.fill)
	filled = filled && n.name != "line" && p.fillAlpha >= 0.1
	stroke, stroked := l.painted(p.stroke)
	stroked = stroked && p.wide > 0 && p.strokeAlpha >= 0.1
	written := n.name == "text" || n.name == "tspan"
	if !filled && !stroked || written && strings.TrimSpace(n.text) == "" {
		return
	}
	l.shapes++
	if filled {
		l.seen = append(l.seen, fill.colors...)
	}
	if stroked {
		l.seen = append(l.seen, stroke.colors...)
	}
	if l.work += len(own["d"]) + len(own["points"]); l.work > mostWork {
		return
	}
	lines, points := l.lines(n, own, p), 0
	for _, one := range lines {
		points += len(one.at)
	}
	if filled || written {
		in := l.cover(lines, p.m, p.fillRule == "evenodd", false)
		if written {
			// Letters leave clear about half of where they are.
			for i := range in {
				in[i] = in[i] && (i+i/grid)%2 == 0
			}
		}
		with, alpha := fill, p.alpha*p.fillAlpha
		if !filled {
			with, alpha = stroke, p.alpha*p.strokeAlpha
		}
		if with.pattern != nil {
			l.tile(with.pattern, in, lines, p, alpha, deep)
		} else {
			l.put(in, with, p, alpha)
		}
	}
	if stroked && !written && points < mostStroked {
		in := l.cover(strokeOf(lines, p.wide, p.cap == "round" || p.cap == "square"), p.m, false, true)
		l.put(in, stroke, p, p.alpha*p.strokeAlpha)
	}
}

// lines are those of a shape, or of the box a text takes, more or less.
func (l *svgLook) lines(n *node, own map[string]string, p paint) []line {
	x := func(key string) float64 { return p.length(own[key], p.view[0]) }
	y := func(key string) float64 { return p.length(own[key], p.view[1]) }
	switch n.name {
	case "path":
		return linesOf(own["d"])
	case "rect":
		rx, ry := x("rx"), y("ry")
		if own["rx"] == "" {
			rx = ry
		} else if own["ry"] == "" {
			ry = rx
		}
		return []line{rounded(x("x"), y("y"), x("width"), y("height"), rx, ry)}
	case "circle":
		r := p.length(own["r"], (p.view[0]+p.view[1])/2)
		return []line{rounded(x("cx")-r, y("cy")-r, 2*r, 2*r, r, r)}
	case "ellipse":
		rx, ry := x("rx"), y("ry")
		return []line{rounded(x("cx")-rx, y("cy")-ry, 2*rx, 2*ry, rx, ry)}
	case "line":
		return []line{{at: []point{{x("x1"), y("y1")}, {x("x2"), y("y2")}}}}
	case "polyline", "polygon":
		one := line{closed: n.name == "polygon"}
		for pair := range slices.Chunk(numbersIn(own["points"]), 2) {
			if len(pair) == 2 {
				one.at = append(one.at, point{pair[0], pair[1]})
			}
		}
		return []line{one}
	}
	wide := 0.6 * p.font * float64(utf8.RuneCountInString(strings.TrimSpace(n.text)))
	at := p.at
	switch p.anchor {
	case "middle":
		at.x -= wide / 2
	case "end":
		at.x -= wide
	}
	if p.middle == "middle" || p.middle == "central" {
		at.y += 0.36 * p.font
	}
	return []line{rounded(at.x, at.y-0.72*p.font, wide, 0.72*p.font, 0, 0)}
}

// painted is what a fill or a stroke is seen with, and whether it paints: a color kamar cannot read does, and has none.
func (l *svgLook) painted(s string) (ink, bool) {
	if m := fallback.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if urlOf.MatchString(s) {
		to := l.ref(s)
		if to != nil && to.name == "pattern" {
			return ink{pattern: to}, true
		}
		return ink{colors: l.stops(to, 0)}, true
	}
	if s = strings.ToLower(s); s == "none" || s == "transparent" {
		return ink{}, false
	}
	c, ok := colorOf(s)
	if !ok {
		return ink{}, true
	}
	return ink{colors: []color.NRGBA{c}}, c.A >= 0x20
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
		if c, ok := colorOf(heir(own["stop-color"], "black", heir(own["color"], "black", "black"))); ok {
			c.A = uint8(float64(c.A) * min(max(part(own["stop-opacity"]), 0), 1))
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return l.stops(l.ids[strings.TrimPrefix(n.attrs["href"], "#")], deep+1)
	}
	return out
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
