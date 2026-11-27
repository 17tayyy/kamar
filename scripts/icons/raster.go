package main

import (
	"image"
	"math"
)

type variant struct {
	// bleed squares the background's corners, for platforms that round or mask the icon themselves.
	bleed bool
	// scale shrinks everything but the background around the centre, to fit a maskable icon's safe zone.
	scale float64
}

func render(ic *icon, px int, v variant) *image.NRGBA {
	k := float64(px) / ic.size
	c := ic.size / 2
	// Shapes painted over each other leave a light seam where they share an edge that falls inside a pixel, as the
	// glyph's base does: the glyph moves at most half a pixel so that its base lies on a pixel's edge.
	f, base := 1.0, math.Inf(-1)
	if v.scale != 0 {
		f = v.scale
	}
	for _, s := range ic.shapes {
		if s.background {
			continue
		}
		for _, poly := range s.polys {
			for _, p := range poly {
				base = math.Max(base, (c+(p.y-c)*f)*k)
			}
		}
	}
	snap := 0.0
	if !math.IsInf(base, -1) {
		snap = math.Round(base) - base
	}
	// Premultiplied colour, so that shapes compose with source-over.
	buf := make([][4]float64, px*px)
	for _, s := range ic.shapes {
		polys := s.polys
		if s.background && v.bleed {
			r := *s.rect
			r[4] = 0
			polys = [][]point{roundRect(r)}
		}
		f, dy := 1.0, 0.0
		if !s.background {
			if v.scale != 0 {
				f = v.scale
			}
			dy = snap
		}
		cov := coverage(polys, px, func(p point) point {
			return point{(c + (p.x-c)*f) * k, (c+(p.y-c)*f)*k + dy}
		})
		col := [4]float64{float64(s.fill.R) / 255, float64(s.fill.G) / 255, float64(s.fill.B) / 255, float64(s.fill.A) / 255}
		for i, a := range cov {
			if a == 0 {
				continue
			}
			sa := col[3] * a
			for j := range 3 {
				buf[i][j] = col[j]*sa + buf[i][j]*(1-sa)
			}
			buf[i][3] = sa + buf[i][3]*(1-sa)
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	for i, p := range buf {
		if p[3] == 0 {
			continue
		}
		o := img.Pix[i*4 : i*4+4]
		for j := range 3 {
			o[j] = to8(p[j] / p[3])
		}
		o[3] = to8(p[3])
	}
	return img
}

func to8(v float64) uint8 {
	return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255))
}

// coverage returns, for each pixel of a px by px image, how much of it the polygons cover, computed exactly from
// the signed area each edge sweeps (the accumulation rasterizer of font-rs). Polygons must not overlap.
func coverage(polys [][]point, px int, xf func(point) point) []float64 {
	acc := make([]float64, px*px+2)
	for _, poly := range polys {
		for i := range poly {
			line(acc, px, xf(poly[i]), xf(poly[(i+1)%len(poly)]))
		}
	}
	out := make([]float64, px*px)
	sum := 0.0
	for i := range out {
		sum += acc[i]
		out[i] = math.Min(1, math.Abs(sum))
		if out[i] < 1e-9 {
			out[i] = 0
		}
	}
	return out
}

func line(acc []float64, w int, p0, p1 point) {
	if p0.y == p1.y {
		return
	}
	dir := 1.0
	if p0.y > p1.y {
		dir, p0, p1 = -1, p1, p0
	}
	dxdy := (p1.x - p0.x) / (p1.y - p0.y)
	x := p0.x
	y0 := int(math.Max(0, p0.y))
	if p0.y < 0 {
		x -= p0.y * dxdy
	}
	end := int(math.Min(float64(w), math.Ceil(p1.y)))
	for y := y0; y < end; y++ {
		row := y * w
		dy := math.Min(float64(y+1), p1.y) - math.Max(float64(y), p0.y)
		xnext := x + dxdy*dy
		d := dy * dir
		x0, x1 := x, xnext
		if x1 < x0 {
			x0, x1 = x1, x0
		}
		x0floor, x1ceil := math.Floor(x0), math.Ceil(x1)
		x0i, x1i := int(x0floor), int(x1ceil)
		if x1i <= x0i+1 {
			xmf := 0.5*(x+xnext) - x0floor
			acc[row+x0i] += d - d*xmf
			acc[row+x0i+1] += d * xmf
		} else {
			s := 1 / (x1 - x0)
			x0f := x0 - x0floor
			a0 := 0.5 * s * (1 - x0f) * (1 - x0f)
			x1f := x1 - x1ceil + 1
			am := 0.5 * s * x1f * x1f
			acc[row+x0i] += d * a0
			if x1i == x0i+2 {
				acc[row+x0i+1] += d * (1 - a0 - am)
			} else {
				a1 := s * (1.5 - x0f)
				acc[row+x0i+1] += d * (a1 - a0)
				for xi := x0i + 2; xi < x1i-1; xi++ {
					acc[row+xi] += d * s
				}
				a2 := a1 + float64(x1i-x0i-3)*s
				acc[row+x1i-1] += d * (1 - a2 - am)
			}
			acc[row+x1i] += d * am
		}
		x = xnext
	}
}
