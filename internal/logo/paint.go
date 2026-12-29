package logo

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"image"
	"image/color"
	_ "image/gif" // an SVG may carry one inside
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// An SVG is painted small, roughly and only to know what goes behind it, by the same pixels as any other image: how much
// each color takes, and what it leaves clear. What is served is the SVG, never this.

// grid is how many points of an image are looked at, along and across.
const grid = 64

// dot is a point of what is painted, its color times how solid it is, and how much of that has a color kamar cannot read.
type dot struct{ r, g, b, a, unread float64 }

type point struct{ x, y float64 }

// matrix moves a point, as the matrix() of an SVG does.
type matrix [6]float64

func (m matrix) of(p point) point {
	return point{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]}
}

// then is m over what n already moved.
func (m matrix) then(n matrix) matrix {
	o := m.of(point{n[4], n[5]})
	return matrix{m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1], m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3], o.x, o.y}
}

func (m matrix) back() (matrix, bool) {
	d := m[0]*m[3] - m[1]*m[2]
	if math.Abs(d) < 1e-12 {
		return m, false
	}
	return matrix{m[3] / d, -m[1] / d, -m[2] / d, m[0] / d, (m[2]*m[5] - m[3]*m[4]) / d, (m[1]*m[4] - m[0]*m[5]) / d}, true
}

var moveRE = regexp.MustCompile(`(?i)(matrix|translate|scale|rotate|skewX|skewY)\s*\(([^()]*)\)`)

// movedBy reads a transform.
func movedBy(s string) matrix {
	m := matrix{1, 0, 0, 1, 0, 0}
	for _, one := range moveRE.FindAllStringSubmatch(s, -1) {
		v := numbersIn(strings.NewReplacer("px", "", "deg", "").Replace(one[2]))
		n := len(v)
		v = append(v, make([]float64, 6)...)
		switch strings.ToLower(one[1]) {
		case "matrix":
			if n == 6 {
				m = m.then(matrix(v[:6]))
			}
		case "translate":
			m = m.then(matrix{1, 0, 0, 1, v[0], v[1]})
		case "scale":
			if n == 1 {
				v[1] = v[0]
			}
			m = m.then(matrix{v[0], 0, 0, v[1], 0, 0})
		case "rotate":
			sin, cos := math.Sincos(v[0] * math.Pi / 180)
			m = m.then(matrix{1, 0, 0, 1, v[1], v[2]}).then(matrix{cos, sin, -sin, cos, 0, 0}).then(matrix{1, 0, 0, 1, -v[1], -v[2]})
		case "skewx":
			m = m.then(matrix{1, 0, math.Tan(v[0] * math.Pi / 180), 1, 0, 0})
		case "skewy":
			m = m.then(matrix{1, math.Tan(v[0] * math.Pi / 180), 0, 1, 0, 0})
		}
	}
	return m
}

// into has the room of a view drawn whole and centered in a box.
func into(view, box [4]float64) matrix {
	if view[2] <= 0 || view[3] <= 0 {
		return matrix{1, 0, 0, 1, box[0], box[1]}
	}
	k := min(box[2]/view[2], box[3]/view[3])
	return matrix{k, 0, 0, k, box[0] + (box[2]-k*view[2])/2 - k*view[0], box[1] + (box[3]-k*view[3])/2 - k*view[1]}
}

// numbersIn are the numbers of a list, up to what is none.
func numbersIn(s string) (out []float64) {
	r := pathReader{s: s}
	for {
		v, ok := r.number()
		if !ok {
			return out
		}
		out = append(out, v)
	}
}

var numberRE = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

// pathReader reads the d of a path, whose numbers may go with nothing between them, as in 1.5.5-2.
type pathReader struct {
	s string
	i int
}

func (r *pathReader) gap() {
	for r.i < len(r.s) && strings.IndexByte(" ,\t\r\n", r.s[r.i]) >= 0 {
		r.i++
	}
}

func (r *pathReader) number() (float64, bool) {
	r.gap()
	n := len(numberRE.FindString(r.s[r.i:]))
	v, err := strconv.ParseFloat(r.s[r.i:r.i+n], 64)
	r.i += n
	return v, err == nil && math.Abs(v) < 1e7
}

// flag is one of the two of an arc, which may go with nothing after it.
func (r *pathReader) flag() (float64, bool) {
	r.gap()
	if r.i >= len(r.s) || r.s[r.i] != '0' && r.s[r.i] != '1' {
		return 0, false
	}
	r.i++
	return float64(r.s[r.i-1] - '0'), true
}

// line is a run of points, and whether it ends where it began.
type line struct {
	at     []point
	closed bool
}

// bends is how many straight parts a curve is painted with.
const bends = 12

// linesOf are the lines of a path, up to what cannot be read in it, as browsers do.
func linesOf(d string) (out []line) {
	r := pathReader{s: d}
	var now, start, last point
	var cmd, before byte
	add := func(p point) {
		if len(out) == 0 || out[len(out)-1].closed {
			out = append(out, line{at: []point{now}})
		}
		out[len(out)-1].at = append(out[len(out)-1].at, p)
	}
	for {
		r.gap()
		if r.i >= len(d) {
			return out
		}
		if c := d[r.i]; c >= 'A' && c != 'e' && c != 'E' {
			cmd = c
			r.i++
		} else if cmd == 'z' || cmd == 'Z' || cmd == 0 {
			return out
		}
		low := cmd | 0x20
		count, known := map[byte]int{'m': 2, 'l': 2, 'h': 1, 'v': 1, 'c': 6, 's': 4, 'q': 4, 't': 2, 'a': 7, 'z': 0}[low]
		if !known {
			return out
		}
		var v [7]float64
		for i := range count {
			var ok bool
			if low == 'a' && (i == 3 || i == 4) {
				v[i], ok = r.flag()
			} else {
				v[i], ok = r.number()
			}
			if !ok {
				return out
			}
		}
		from := point{}
		if cmd == low {
			from = now
		}
		at := func(i int) point { return point{from.x + v[i], from.y + v[i+1]} }
		// The point a smooth curve leaves by is the other side of the one the last curve came by.
		smooth := now
		if low == 's' && (before == 'c' || before == 's') || low == 't' && (before == 'q' || before == 't') {
			smooth = point{2*now.x - last.x, 2*now.y - last.y}
		}
		curve := func(a, b, to point) {
			p := now
			for i := 1; i <= bends; i++ {
				t := float64(i) / bends
				u := 1 - t
				k := [4]float64{u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t}
				add(point{k[0]*p.x + k[1]*a.x + k[2]*b.x + k[3]*to.x, k[0]*p.y + k[1]*a.y + k[2]*b.y + k[3]*to.y})
			}
			now = to
		}
		round := func(by, to point) {
			curve(point{now.x + (by.x-now.x)*2/3, now.y + (by.y-now.y)*2/3}, point{to.x + (by.x-to.x)*2/3, to.y + (by.y-to.y)*2/3}, to)
			last = by
		}
		switch low {
		case 'm':
			now = at(0)
			start = now
			out = append(out, line{at: []point{now}})
			// More points after it are lines.
			cmd--
		case 'l':
			add(at(0))
			now = at(0)
		case 'h':
			add(point{from.x + v[0], now.y})
			now.x = from.x + v[0]
		case 'v':
			add(point{now.x, from.y + v[0]})
			now.y = from.y + v[0]
		case 'c':
			last = at(2)
			curve(at(0), at(2), at(4))
		case 's':
			last = at(0)
			curve(smooth, at(0), at(2))
		case 'q':
			round(at(0), at(2))
		case 't':
			round(smooth, at(0))
		case 'a':
			to := at(5)
			for _, p := range arc(now, to, v[0], v[1], v[2], v[3] == 1, v[4] == 1) {
				add(p)
			}
			now = to
		case 'z':
			if len(out) > 0 {
				out[len(out)-1].closed = true
			}
			now = start
		}
		before = low
	}
}

// arc are the points of the part of an ellipse that goes from one point to another, as SVG says it.
func arc(from, to point, rx, ry, turn float64, large, sweep bool) (out []point) {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || from == to {
		return []point{to}
	}
	sin, cos := math.Sincos(turn * math.Pi / 180)
	dx, dy := (from.x-to.x)/2, (from.y-to.y)/2
	x, y := cos*dx+sin*dy, cos*dy-sin*dx
	if k := x*x/(rx*rx) + y*y/(ry*ry); k > 1 {
		rx, ry = rx*math.Sqrt(k), ry*math.Sqrt(k)
	}
	below := rx*rx*y*y + ry*ry*x*x
	k := math.Sqrt(max(0, (rx*rx*ry*ry-below)/below))
	if large == sweep {
		k = -k
	}
	cx, cy := k*rx*y/ry, -k*ry*x/rx
	a := math.Atan2((y-cy)/ry, (x-cx)/rx)
	b := math.Atan2((-y-cy)/ry, (-x-cx)/rx) - a
	if sweep && b < 0 {
		b += 2 * math.Pi
	} else if !sweep && b > 0 {
		b -= 2 * math.Pi
	}
	const parts = 2 * bends
	for i := 1; i < parts; i++ {
		s, c := math.Sincos(a + b*float64(i)/parts)
		px, py := rx*c+cx, ry*s+cy
		out = append(out, point{cos*px - sin*py + (from.x+to.x)/2, sin*px + cos*py + (from.y+to.y)/2})
	}
	return append(out, to)
}

// rounded is a rectangle with its corners as an ellipse's, which has nothing else when they take all of it.
func rounded(x, y, w, h, rx, ry float64) line {
	rx, ry = min(rx, w/2), min(ry, h/2)
	if rx <= 0 || ry <= 0 {
		return line{[]point{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}, true}
	}
	l := line{closed: true}
	for i, at := range []point{{x + w - rx, y + h - ry}, {x + rx, y + h - ry}, {x + rx, y + ry}, {x + w - rx, y + ry}} {
		for j := range bends + 1 {
			sin, cos := math.Sincos((float64(i) + float64(j)/bends) * math.Pi / 2)
			l.at = append(l.at, point{at.x + rx*cos, at.y + ry*sin})
		}
	}
	return l
}

// strokeOf is what a stroke covers: each part as wide as it is, with its joints as if round.
func strokeOf(in []line, wide float64, ends bool) (out []line) {
	half := wide / 2
	for _, l := range in {
		at := l.at
		if l.closed && len(at) > 1 {
			at = append(slices.Clone(at), at[0])
		}
		for i, p := range at {
			if ends || l.closed || i > 0 && i < len(at)-1 {
				const cut = 0.41421356
				out = append(out, line{[]point{{p.x + half, p.y - cut*half}, {p.x + half, p.y + cut*half}, {p.x + cut*half, p.y + half}, {p.x - cut*half, p.y + half},
					{p.x - half, p.y + cut*half}, {p.x - half, p.y - cut*half}, {p.x - cut*half, p.y - half}, {p.x + cut*half, p.y - half}}, true})
			}
			if i == 0 {
				continue
			}
			was := at[i-1]
			long := math.Hypot(p.x-was.x, p.y-was.y)
			if long == 0 {
				continue
			}
			nx, ny := (was.y-p.y)/long*half, (p.x-was.x)/long*half
			out = append(out, line{[]point{{was.x - nx, was.y - ny}, {p.x - nx, p.y - ny}, {p.x + nx, p.y + ny}, {was.x + nx, was.y + ny}}, true})
		}
	}
	return out
}

// mostWork is how much is painted of an SVG, in edges and points: a small file may draw a great deal.
const mostWork = 4_000_000

// mostStroked is how many points of a line its stroke is painted along.
const mostStroked = 20_000

// cover says which points are inside the lines, moved by m. Those of a stroke all turn the same way, to be one with those
// they are over.
func (l *svgLook) cover(in []line, m matrix, evenOdd, stroke bool) []bool {
	type cross struct {
		x  float64
		up int
	}
	rows := make([][]cross, grid)
	for _, one := range in {
		at := make([]point, len(one.at))
		area := 0.0
		for i, p := range one.at {
			if at[i] = m.of(p); !(math.Abs(at[i].x)+math.Abs(at[i].y) < 1e9) {
				return make([]bool, grid*grid)
			}
		}
		for i, p := range at {
			q := at[(i+1)%len(at)]
			area += p.x*q.y - q.x*p.y
		}
		for i, p := range at {
			l.work++
			q, up := at[(i+1)%len(at)], 1
			if stroke && area < 0 {
				up = -1
			}
			if p.y > q.y {
				p, q, up = q, p, -up
			}
			// A point is inside by its middle.
			for y := max(0, int(math.Ceil(min(max(p.y, -1), grid+1)-0.5))); y < grid && float64(y)+0.5 < q.y; y++ {
				if l.work++; l.work > mostWork {
					return make([]bool, grid*grid)
				}
				rows[y] = append(rows[y], cross{p.x + (q.x-p.x)*(float64(y)+0.5-p.y)/(q.y-p.y), up})
			}
		}
	}
	inside := make([]bool, grid*grid)
	for y, row := range rows {
		slices.SortFunc(row, func(a, b cross) int { return cmp.Compare(a.x, b.x) })
		wind := 0
		for i, c := range row {
			if wind += c.up; i+1 == len(row) || evenOdd && i%2 == 1 || !evenOdd && wind == 0 {
				continue
			}
			to := min(max(row[i+1].x, 0), grid)
			for x := int(math.Ceil(min(max(c.x, 0), grid) - 0.5)); x < grid && float64(x)+0.5 < to; x++ {
				inside[y*grid+x] = true
			}
		}
	}
	return inside
}

// ink is what a shape is painted with: a color, those of a gradient, or one that cannot be read.
type ink struct {
	colors []color.NRGBA
	// pattern is what is drawn inside the shape instead.
	pattern *node
}

// put paints the points of a shape, seen as much as alpha says. A gradient goes from corner to corner, whichever way it does.
func (l *svgLook) put(in []bool, with ink, p paint, alpha float64) {
	x0, y0, x1, y1 := grid, grid, 0, 0
	for i, on := range in {
		if on {
			x0, y0, x1, y1 = min(x0, i%grid), min(y0, i/grid), max(x1, i%grid), max(y1, i/grid)
		}
	}
	l.work += len(in) / 4
	for i, on := range in {
		if !on {
			continue
		}
		c, known := color.NRGBA{A: 255}, len(with.colors) > 0
		if known {
			t := float64(i%grid-x0+i/grid-y0) / float64(max(1, x1-x0+y1-y0)) * float64(len(with.colors)-1)
			a, b := with.colors[int(t)], with.colors[min(int(t)+1, len(with.colors)-1)]
			k := t - math.Floor(t)
			mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-k) + float64(b)*k)) }
			c = color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), mix(a.A, b.A)}
		}
		l.dab(i, c, known, p, alpha)
	}
}

// dab paints a point over what it had.
func (l *svgLook) dab(i int, c color.NRGBA, known bool, p paint, alpha float64) {
	alpha *= float64(c.A) / 255
	if p.clip != nil {
		alpha *= p.clip[i]
	}
	d := &l.dots[i]
	rest := 1 - alpha
	d.r, d.g, d.b = d.r*rest+float64(c.R)*alpha, d.g*rest+float64(c.G)*alpha, d.b*rest+float64(c.B)*alpha
	d.a, d.unread = d.a*rest+alpha, d.unread*rest
	if !known {
		d.unread += alpha
	}
}

// stencil is how much of each point is seen through a clip or through a mask, by how light it is or, when it says so, by how
// solid. What kamar cannot read of a mask lets it be seen.
func (l *svgLook) stencil(n *node, m matrix, p paint, deep int) []float64 {
	if l.work > mostWork || l.whole {
		return p.clip
	}
	l.cut = true
	was, shapes, seen := l.dots, l.shapes, l.seen
	l.dots = make([]dot, grid*grid)
	l.work += grid * grid
	in := bare(m, p.view)
	in.clips = n.name == "clipPath"
	own := l.own(n)
	in.inherit(own)
	for _, c := range n.in {
		l.walk(c, in, deep+1, false)
	}
	light := n.name == "mask" && own["mask-type"] != "alpha"
	out := make([]float64, grid*grid)
	for i, d := range l.dots {
		if out[i] = d.a; light {
			out[i] = (0.299*d.r+0.587*d.g+0.114*d.b)/255 + d.unread
		}
		if p.clip != nil {
			out[i] *= p.clip[i]
		}
	}
	l.dots, l.shapes, l.seen = was, shapes, seen
	return out
}

// picture paints an image an SVG has inside, whole and centered in its room.
func (l *svgLook) picture(n *node, own map[string]string, p paint) {
	img, read := l.images[n]
	if !read {
		if _, data, ok := strings.Cut(n.attrs["href"], ","); ok {
			raw, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
			if c, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && l.pixels+c.Width*c.Height <= mostSide*mostSide {
				l.pixels += c.Width * c.Height
				img, _, _ = image.Decode(bytes.NewReader(raw))
			}
		}
		l.images[n] = img
	}
	size := image.Rect(0, 0, 1, 1)
	if img != nil {
		size = img.Bounds()
	}
	wide, high := float64(size.Dx()), float64(size.Dy())
	w, h := p.length(own["width"], p.view[0]), p.length(own["height"], p.view[1])
	switch {
	case w == 0 && h == 0:
		w, h = wide, high
	case w == 0:
		w = h * wide / high
	case h == 0:
		h = w * high / wide
	}
	box := [4]float64{p.length(own["x"], p.view[0]), p.length(own["y"], p.view[1]), w, h}
	at := into([4]float64{0, 0, wide, high}, box)
	if strings.HasPrefix(own["preserveAspectRatio"], "none") {
		at = matrix{w / wide, 0, 0, h / high, box[0], box[1]}
	}
	back, ok := p.m.then(at).back()
	if !ok {
		return
	}
	l.work += grid * grid
	for i := range l.dots {
		q := back.of(point{float64(i%grid) + 0.5, float64(i/grid) + 0.5})
		if q.x < 0 || q.y < 0 || q.x >= wide || q.y >= high {
			continue
		}
		c := color.NRGBA{A: 255}
		if img != nil {
			c = color.NRGBAModel.Convert(img.At(size.Min.X+int(q.x), size.Min.Y+int(q.y))).(color.NRGBA)
		}
		l.dab(i, c, img != nil, p, p.alpha)
	}
}

// tile paints what a pattern has inside the points of a shape, whose box is that of its lines. It is painted once, though
// it is seen again and again.
func (l *svgLook) tile(n *node, in []bool, lines []line, p paint, alpha float64, deep int) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, one := range lines {
		for _, q := range one.at {
			x0, y0, x1, y1 = min(x0, q.x), min(y0, q.y), max(x1, q.x), max(y1, q.y)
		}
	}
	if !(x1 > x0 && y1 > y0) {
		return
	}
	own := l.own(n)
	of := matrix{x1 - x0, 0, 0, y1 - y0, x0, y0}
	at := p.m.then(movedBy(own["patternTransform"]))
	box := [4]float64{p.length(own["x"], 1), p.length(own["y"], 1), p.length(own["width"], 1), p.length(own["height"], 1)}
	if own["patternUnits"] != "userSpaceOnUse" {
		o := of.of(point{box[0], box[1]})
		box = [4]float64{o.x, o.y, box[2] * of[0], box[3] * of[3]}
	}
	switch view := numbersIn(own["viewBox"]); {
	case len(view) == 4:
		at = at.then(into([4]float64(view), box))
	case own["patternContentUnits"] == "objectBoundingBox":
		at = at.then(of)
	default:
		at = at.then(matrix{1, 0, 0, 1, box[0], box[1]})
	}
	inside := bare(at, p.view)
	inside.alpha = alpha
	inside.clip = make([]float64, grid*grid)
	l.work += grid * grid
	for i, on := range in {
		if on {
			if inside.clip[i] = 1; p.clip != nil {
				inside.clip[i] = p.clip[i]
			}
		}
	}
	inside.inherit(own)
	for _, c := range n.in {
		l.walk(c, inside, deep+1, false)
	}
}

// plate says what goes behind the image. One whose colors kamar cannot read is taken for a black one.
func (l *svgLook) plate() Plate {
	var solid []color.NRGBA
	clear, unread := 0, 0
	for _, d := range l.dots {
		if d.a < 0.94 {
			clear++
		}
		switch known := d.a - d.unread; {
		case d.a < 0.25:
		case known < d.unread:
			unread++
		default:
			solid = append(solid, color.NRGBA{uint8(min(d.r/known, 255)), uint8(min(d.g/known, 255)), uint8(min(d.b/known, 255)), 255})
		}
	}
	if len(solid)+unread == 0 {
		// It is too thin to be painted so small, or out of where kamar takes it to be.
		solid, clear = l.seen, len(l.dots)
	}
	if len(solid) == 0 {
		return LightIn
	}
	return plateFor(solid, unread, clear, len(l.dots))
}
