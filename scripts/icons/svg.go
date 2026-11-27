package main

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
)

type point struct{ x, y float64 }

// shape is one filled element of the icon: closed polygons in viewBox units, and whether it is the background, a
// rect that covers the whole viewBox.
type shape struct {
	polys      [][]point
	fill       color.NRGBA
	background bool
	// rect keeps a rect's geometry so that a variant can square its corners.
	rect *[5]float64
}

type icon struct {
	size   float64
	shapes []shape
}

// parseSVG reads the subset of SVG the icon uses: a square viewBox at 0 0, and rects and paths filled with a hex
// colour, paths with M, L, H, V, A and Z only. Anything else is an error, so that a new icon cannot be drawn wrong.
func parseSVG(r io.Reader) (*icon, error) {
	dec := xml.NewDecoder(r)
	ic := &icon{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attr := map[string]string{}
		for _, a := range el.Attr {
			attr[a.Name.Local] = a.Value
		}
		switch el.Name.Local {
		case "svg":
			f := strings.Fields(attr["viewBox"])
			if len(f) != 4 || f[0] != "0" || f[1] != "0" || f[2] != f[3] {
				return nil, fmt.Errorf("viewBox %q: want a square at 0 0", attr["viewBox"])
			}
			ic.size, err = strconv.ParseFloat(f[2], 64)
			if err != nil {
				return nil, err
			}
		case "rect":
			var v [5]float64
			for i, k := range []string{"x", "y", "width", "height", "rx"} {
				if s, ok := attr[k]; ok {
					if v[i], err = strconv.ParseFloat(s, 64); err != nil {
						return nil, fmt.Errorf("rect %s: %w", k, err)
					}
				}
			}
			fill, err := parseFill(attr["fill"])
			if err != nil {
				return nil, err
			}
			bg := v[0] == 0 && v[1] == 0 && v[2] == ic.size && v[3] == ic.size
			ic.shapes = append(ic.shapes, shape{polys: [][]point{roundRect(v)}, fill: fill, background: bg, rect: &v})
		case "path":
			polys, err := parsePath(attr["d"])
			if err != nil {
				return nil, err
			}
			fill, err := parseFill(attr["fill"])
			if err != nil {
				return nil, err
			}
			ic.shapes = append(ic.shapes, shape{polys: polys, fill: fill})
		default:
			return nil, fmt.Errorf("unsupported element <%s>", el.Name.Local)
		}
	}
	if ic.size == 0 {
		return nil, fmt.Errorf("no <svg> with a viewBox")
	}
	return ic, nil
}

func parseFill(s string) (color.NRGBA, error) {
	if len(s) != 7 || s[0] != '#' {
		return color.NRGBA{}, fmt.Errorf("fill %q: want #rrggbb", s)
	}
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("fill %q: %w", s, err)
	}
	return color.NRGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 0xff}, nil
}

// roundRect flattens a rect with rounded corners (x, y, width, height, rx) into a polygon.
func roundRect(v [5]float64) []point {
	x, y, w, h, r := v[0], v[1], v[2], v[3], math.Min(v[4], math.Min(v[2], v[3])/2)
	if r <= 0 {
		return []point{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	}
	const steps = 64
	var p []point
	corners := []struct{ cx, cy, from float64 }{
		{x + w - r, y + r, -math.Pi / 2},
		{x + w - r, y + h - r, 0},
		{x + r, y + h - r, math.Pi / 2},
		{x + r, y + r, math.Pi},
	}
	for _, c := range corners {
		for i := 0; i <= steps; i++ {
			a := c.from + math.Pi/2*float64(i)/steps
			p = append(p, point{c.cx + r*math.Cos(a), c.cy + r*math.Sin(a)})
		}
	}
	return p
}

func parsePath(d string) ([][]point, error) {
	var toks []string
	for i := 0; i < len(d); {
		c := d[i]
		switch {
		case c == ' ' || c == ',' || c == '\n' || c == '\t':
			i++
		case strings.IndexByte("MmLlHhVvAaZz", c) >= 0:
			toks = append(toks, string(c))
			i++
		case c == '-' || c == '.' || (c >= '0' && c <= '9'):
			j, dot := i+1, c == '.'
			for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' && !dot) {
				dot = dot || d[j] == '.'
				j++
			}
			toks = append(toks, d[i:j])
			i = j
		default:
			return nil, fmt.Errorf("path %q: unsupported %q", d, c)
		}
	}
	var polys [][]point
	var cur []point
	var pos, start point
	cmd := ""
	num := func(i *int) (float64, error) {
		if *i >= len(toks) {
			return 0, fmt.Errorf("path %q: missing number", d)
		}
		v, err := strconv.ParseFloat(toks[*i], 64)
		*i++
		return v, err
	}
	for i := 0; i < len(toks); {
		if t := toks[i]; strings.Contains("MmLlHhVvAaZz", t) {
			cmd = t
			i++
			if cmd == "Z" || cmd == "z" {
				if len(cur) > 0 {
					polys = append(polys, cur)
				}
				cur, pos = nil, start
				continue
			}
		} else if cmd == "" || cmd == "Z" || cmd == "z" {
			return nil, fmt.Errorf("path %q: number without a command", d)
		}
		rel := cmd == strings.ToLower(cmd)
		var p point
		var arcPts []point
		switch strings.ToUpper(cmd) {
		case "A":
			var v [7]float64
			for j := range v {
				n, err := num(&i)
				if err != nil {
					return nil, err
				}
				v[j] = n
			}
			p = point{v[5], v[6]}
			if rel {
				p = point{pos.x + v[5], pos.y + v[6]}
			}
			arcPts = arc(pos, p, v[0], v[1], v[2], v[3] != 0, v[4] != 0)
		case "M", "L":
			x, err := num(&i)
			if err != nil {
				return nil, err
			}
			y, err := num(&i)
			if err != nil {
				return nil, err
			}
			p = point{x, y}
			if rel {
				p = point{pos.x + x, pos.y + y}
			}
		case "H":
			x, err := num(&i)
			if err != nil {
				return nil, err
			}
			p = point{x, pos.y}
			if rel {
				p.x += pos.x
			}
		case "V":
			y, err := num(&i)
			if err != nil {
				return nil, err
			}
			p = point{pos.x, y}
			if rel {
				p.y += pos.y
			}
		}
		if cmd == "M" || cmd == "m" {
			if len(cur) > 0 {
				polys = append(polys, cur)
			}
			cur, start = nil, p
			cmd = map[bool]string{true: "l", false: "L"}[rel]
		}
		cur = append(cur, arcPts...)
		cur = append(cur, p)
		pos = p
	}
	if len(cur) > 0 {
		polys = append(polys, cur)
	}
	return polys, nil
}

// arc flattens an SVG elliptical arc from p0 to p1 into the points between them, following the endpoint to centre
// conversion of SVG 1.1, appendix F.6.
func arc(p0, p1 point, rx, ry, rot float64, large, sweep bool) []point {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if p0 == p1 || rx == 0 || ry == 0 {
		return nil
	}
	sin, cos := math.Sincos(rot * math.Pi / 180)
	dx, dy := (p0.x-p1.x)/2, (p0.y-p1.y)/2
	x1, y1 := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	k := math.Sqrt(math.Max(0, num) / (rx*rx*y1*y1 + ry*ry*x1*x1))
	if large == sweep {
		k = -k
	}
	cx1, cy1 := k*rx*y1/ry, -k*ry*x1/rx
	cx, cy := cos*cx1-sin*cy1+(p0.x+p1.x)/2, sin*cx1+cos*cy1+(p0.y+p1.y)/2
	from := math.Atan2((y1-cy1)/ry, (x1-cx1)/rx)
	delta := math.Atan2((-y1-cy1)/ry, (-x1-cx1)/rx) - from
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	} else if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	steps := int(math.Ceil(math.Abs(delta) / (math.Pi / 2) * 64))
	var pts []point
	for i := 1; i < steps; i++ {
		a := from + delta*float64(i)/float64(steps)
		ex, ey := rx*math.Cos(a), ry*math.Sin(a)
		pts = append(pts, point{cos*ex - sin*ey + cx, sin*ex + cos*ey + cy})
	}
	return pts
}
