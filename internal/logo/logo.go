// Package logo readies the image a project is told by: one its repositories carry, one the user uploads or one an agent
// draws. What comes out is a PNG with nothing but its pixels, or an SVG with nothing that runs or loads.
package logo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Max is the most bytes the user may upload, and side the most pixels a logo is kept with.
const (
	Max      = 1 << 20
	side     = 256
	mostSide = 4096
)

var (
	// ErrType is the error of a file that is no image kamar takes as a logo.
	ErrType = errors.New("a logo is a PNG, JPG, WebP, SVG or ICO image")
	// ErrBig is the error of a file of more than Max bytes, or of more pixels than kamar reads.
	ErrBig = errors.New("a logo takes up to 1 MB")
	// ErrEmpty is the error of an image that shows nothing.
	ErrEmpty = errors.New("the image shows nothing")
)

// Logo is an image ready to be a logo.
type Logo struct {
	// Ext is png or svg.
	Ext  string
	Data []byte
	// Width and Height are those of the image it came from.
	Width, Height int
	Plate         Plate
}

// Plate is what goes behind a logo for it to be seen both on a light and on a dark page: nothing for one that fills its
// square, light, or dark; and with In, the logo goes inside with some room around.
type Plate string

const (
	None    Plate = "none"
	Light   Plate = "light"
	Dark    Plate = "dark"
	LightIn Plate = "light-in"
	DarkIn  Plate = "dark-in"
)

// The first word of a logo's id says where it came from.
const (
	OfRepo = "repo"
	Mine   = "mine"
	Drawn  = "drawn"
)

var idRE = regexp.MustCompile(`^(repo|mine|drawn)-[0-9a-f]{16}-(none|light|dark|light-in|dark-in)\.(png|svg)$`)

// IsID says whether id is one Save gives.
func IsID(id string) bool { return idRE.MatchString(id) }

// From is where the logo of an id came from.
func From(id string) string {
	if m := idRE.FindStringSubmatch(id); m != nil {
		return m[1]
	}
	return ""
}

// Save keeps a logo in dir and gives its id, which changes with its content.
func Save(dir, from string, l Logo) (string, error) {
	sum := sha256.Sum256(l.Data)
	id := from + "-" + hex.EncodeToString(sum[:8]) + "-" + string(l.Plate) + "." + l.Ext
	path := filepath.Join(dir, id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".new-")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(l.Data)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return id, os.Rename(f.Name(), path)
}

// Kept says whether dir has the logo id.
func Kept(dir, id string) bool {
	if !IsID(id) {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, id))
	return err == nil
}

// Policy is what a logo opened by its address may do: draw itself, and neither run nor load anything.
const Policy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

// Serve answers with the logo id kept in dir, or says there is none. Its address changes with it, so that it is never
// asked for twice.
func Serve(w http.ResponseWriter, r *http.Request, dir, id string) bool {
	if !Kept(dir, id) {
		return false
	}
	w.Header().Set("Content-Type", map[string]string{".png": "image/png", ".svg": "image/svg+xml"}[filepath.Ext(id)])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", Policy)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(dir, id))
	return true
}

// Read readies an image as a logo.
func Read(data []byte) (Logo, error) {
	var read func([]byte) (image.Image, error)
	turn := 1
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		read = func(b []byte) (image.Image, error) {
			return decode(b, func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) },
				func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) })
		}
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		turn = turnOf(data)
		read = func(b []byte) (image.Image, error) {
			return decode(b, func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) },
				func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) })
		}
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		read = func(b []byte) (image.Image, error) {
			return decode(b, func(b []byte) (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(b)) },
				func(b []byte) (image.Image, error) { return webp.Decode(bytes.NewReader(b)) })
		}
	case bytes.HasPrefix(data, []byte{0, 0, 1, 0}):
		read = readICO
	case bytes.Contains(data[:min(len(data), 4096)], []byte("<svg")):
		return readSVG(data)
	default:
		return Logo{}, ErrType
	}
	img, err := read(data)
	if err != nil {
		return Logo{}, err
	}
	b := img.Bounds()
	l := Logo{Ext: "png", Width: b.Dx(), Height: b.Dy()}
	if l.Plate, err = plateOf(img); err != nil {
		return Logo{}, err
	}
	if most := max(b.Dx(), b.Dy()); most > side {
		w, h := max(1, b.Dx()*side/most), max(1, b.Dy()*side/most)
		small := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(small, small.Bounds(), img, b, draw.Src, nil)
		img = small
	}
	if img = upright(img, turn); turn >= 5 {
		l.Width, l.Height = l.Height, l.Width
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return Logo{}, err
	}
	l.Data = out.Bytes()
	return l, nil
}

// decode reads an image once it knows it has no more pixels than kamar reads, as a small file may have a great many.
func decode(data []byte, config func([]byte) (image.Config, error), whole func([]byte) (image.Image, error)) (image.Image, error) {
	c, err := config(data)
	if err != nil {
		return nil, ErrType
	}
	if c.Width > mostSide || c.Height > mostSide {
		return nil, ErrBig
	}
	img, err := whole(data)
	if err != nil {
		return nil, ErrType
	}
	return img, nil
}

// plateOf says what goes behind an image, by its pixels: whatever is transparent or of one color needs it. One that fills
// its square but for its corners takes all of it, as the icons of apps do.
func plateOf(img image.Image) (Plate, error) {
	b := img.Bounds()
	nx, ny := min(grid, b.Dx()), min(grid, b.Dy())
	var solid []color.NRGBA
	clear := 0
	for y := range ny {
		for x := range nx {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+(2*x+1)*b.Dx()/(2*nx), b.Min.Y+(2*y+1)*b.Dy()/(2*ny))).(color.NRGBA)
			if c.A < 0xf0 {
				clear++
			}
			if c.A >= 0x40 {
				solid = append(solid, c)
			}
		}
	}
	if len(solid) == 0 {
		return None, ErrEmpty
	}
	return plateFor(solid, 0, clear, nx*ny), nil
}

// plateFor is the plate for the colors of the points of an image that show, given how many more have one kamar cannot read
// and how many are clear, of all it has.
func plateFor(solid []color.NRGBA, unread, clear, all int) Plate {
	var r, g, bl, lum float64
	for _, c := range solid {
		r, g, bl, lum = r+float64(c.R), g+float64(c.G), bl+float64(c.B), lum+luminance(c)
	}
	n := float64(len(solid))
	r, g, bl, lum = r/n, g/n, bl/n, lum/n
	other := unread
	for _, c := range solid {
		if math.Hypot(math.Hypot(float64(c.R)-r, float64(c.G)-g), float64(c.B)-bl) > 40 {
			other++
		}
	}
	oneColor := float64(other) < 0.03*float64(len(solid)+unread)
	if clear == 0 && !oneColor {
		return None
	}
	return behind(lum, float64(clear) < 0.24*float64(all) && !oneColor)
}

func behind(lum float64, full bool) Plate {
	switch {
	case lum > 0.6 && full:
		return Dark
	case lum > 0.6:
		return DarkIn
	case full:
		return Light
	}
	return LightIn
}

// luminance is how light a color looks, from 0 to 1.
func luminance(c color.NRGBA) float64 {
	return (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255
}
