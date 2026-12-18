// Command icons makes every icon of kamar, for the web and the desktop app, from the two SVGs beside it:
// icon.svg for 48 px and up, icon-small.svg, thicker, for 32 px and less. Run it from the repository's root:
//
//	go run ./scripts/icons
package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"sort"
)

const src = "scripts/icons"

// maskable is how much the glyph shrinks in a maskable icon, to keep it well inside the safe zone, the central
// circle 80 % wide.
const maskable = 0.8

func main() {
	if err := run("."); err != nil {
		fmt.Fprintln(os.Stderr, "icons:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	out, err := generate(root)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(out))
	for name := range out {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(root, name), out[name], 0o644); err != nil {
			return err
		}
		fmt.Printf("%8d  %s\n", len(out[name]), name)
	}
	return nil
}

// generate returns every file it makes, by its path from root.
func generate(root string) (map[string][]byte, error) {
	read := func(name string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s not found: run this from the repository's root", name)
		}
		return b, err
	}
	large, err := read(src + "/icon.svg")
	if err != nil {
		return nil, err
	}
	small, err := read(src + "/icon-small.svg")
	if err != nil {
		return nil, err
	}
	manifest, err := read("app/windows.manifest")
	if err != nil {
		return nil, err
	}
	big, err := parseSVG(bytes.NewReader(large))
	if err != nil {
		return nil, fmt.Errorf("icon.svg: %w", err)
	}
	little, err := parseSVG(bytes.NewReader(small))
	if err != nil {
		return nil, fmt.Errorf("icon-small.svg: %w", err)
	}

	cache := map[string][]byte{}
	var failed error
	draw := func(px int, v variant) []byte {
		ic := big
		if px <= 32 {
			ic = little
		}
		key := fmt.Sprint(px, v)
		if b, ok := cache[key]; ok {
			return b
		}
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, render(ic, px, v)); err != nil {
			failed = err
		}
		cache[key] = b.Bytes()
		return b.Bytes()
	}
	plain, bleed, mask := variant{}, variant{bleed: true}, variant{bleed: true, scale: maskable}

	var win []sized
	for _, px := range []int{256, 64, 48, 32, 24, 16} {
		win = append(win, sized{px, draw(px, plain)})
	}
	out := map[string][]byte{
		"web/public/icon.svg":              small,
		"ui/public/icon.svg":               small,
		"web/public/icon-192.png":          draw(192, plain),
		"web/public/icon-512.png":          draw(512, plain),
		"web/public/icon-maskable-192.png": draw(192, mask),
		"web/public/icon-maskable-512.png": draw(512, mask),
		"web/public/apple-touch-icon.png":  draw(180, bleed),
		"app/icon.png":                     draw(512, plain),
		"app/icon-tray.png":                draw(32, plain),
		"app/icon.ico":                     ico(win),
		"app/rsrc_windows_amd64.syso":      syso(winResources(win, "Kamar", manifest)),
		"app/icon.icns": icns([]icnsEntry{
			{"icp4", draw(16, plain)},
			{"icp5", draw(32, plain)},
			{"ic11", draw(32, plain)},
			{"ic12", draw(64, plain)},
			{"ic07", draw(128, plain)},
			{"ic13", draw(256, plain)},
			{"ic08", draw(256, plain)},
			{"ic14", draw(512, plain)},
			{"ic09", draw(512, plain)},
			{"ic10", draw(1024, plain)},
		}),
	}
	return out, failed
}
