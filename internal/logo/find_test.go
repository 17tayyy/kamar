package logo

import (
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
)

// repoWith is a repository with these files, and the commit that has them.
func repoWith(t *testing.T, files map[string][]byte) (dir, commit string) {
	t.Helper()
	dir = t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-q", "--allow-empty", "-m", "x")
	return dir, git("rev-parse", "HEAD")
}

func icon(t *testing.T, w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(3 * x), uint8(5 * y), 120, 255})
		}
	}
	return pngOf(t, img)
}

const shape = `<svg viewBox="0 0 32 32"><circle cx="16" cy="16" r="12" fill="#a03"/></svg>`

// viteOld is the logo Vite started its projects with for years, cut to what tells it.
const viteOld = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 257"><defs><linearGradient id="a"><stop stop-color="#41D1FF"/><stop offset="1" stop-color="#BD34FE"/></linearGradient></defs><path fill="url(#a)" d="M255 37 134 252z"/></svg>`

func TestTheLogoOfARepository(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string][]byte
		want  string
	}{
		"the largest icon": {map[string][]byte{"public/favicon.png": icon(t, 32, 32), "public/icon-192.png": icon(t, 192, 192), "app/logo.png": icon(t, 64, 64)}, "public/icon-192.png"},
		"a square one before a larger one that is not": {map[string][]byte{"logo.png": icon(t, 256, 210), "favicon.png": icon(t, 48, 48)}, "favicon.png"},
		"the logo of its README":                       {map[string][]byte{"README.md": []byte("# Shop\n![Logo](./docs/art/shop-mascot.svg)\n![Screens](docs/screen.png)"), "docs/art/shop-mascot.svg": []byte(shape), "docs/screen.png": icon(t, 200, 200)}, "docs/art/shop-mascot.svg"},
		"the logo of its README by its address":        {map[string][]byte{"README.md": []byte(`<img alt="logo" src="https://raw.example.com/acme/shop/main/docs/art/hat.svg?raw=true">`), "docs/art/hat.svg": []byte(shape)}, "docs/art/hat.svg"},
		"one with the name of the project":             {map[string][]byte{"brand/shop-logo.svg": []byte(shape)}, "brand/shop-logo.svg"},
		"not Vite's":                                   {map[string][]byte{"public/favicon.svg": []byte(viteOld), "public/vite.svg": []byte(viteOld), "src/assets/react.svg": []byte(shape)}, ""},
		"not a long one":                               {map[string][]byte{"logo.png": icon(t, 240, 60)}, ""},
		"not a badge":                                  {map[string][]byte{"README.md": []byte("![logo badge](docs/build.svg)"), "docs/build.svg": []byte(shape)}, ""},
		"not the logo of something else":               {map[string][]byte{"src/icons/logo-github.svg": []byte(shape), "web/google-icon.svg": []byte(shape)}, ""},
		"not that of its tests":                        {map[string][]byte{"testdata/logo.svg": []byte(shape), "node_modules/x/logo.svg": []byte(shape)}, ""},
		"none":                                         {map[string][]byte{"main.go": []byte("package main")}, ""},
	} {
		dir, commit := repoWith(t, c.files)
		found, ok, err := In(t.Context(), dir, commit, "shop")
		if err != nil || ok != (c.want != "") || found.Path != c.want {
			t.Errorf("%s: %q, %v, %v", name, found.Path, ok, err)
		}
	}
}

// TestTheIconsOfTemplatesAreKnownByTheirContent: the list has the hashes git gives the icons that come with a template.
func TestTheIconsOfTemplatesAreKnownByTheirContent(t *testing.T) {
	if len(templates) < 100 {
		t.Fatalf("kamar knows %d icons of templates", len(templates))
	}
	dir, commit := repoWith(t, map[string][]byte{"public/favicon.svg": []byte(shape)})
	files, err := repo.Files(t.Context(), dir, commit)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if _, ok, _ := In(t.Context(), dir, commit, "shop"); !ok {
		t.Fatal("an icon of its own is not found")
	}
	templates[files[0].Hash] = true
	defer delete(templates, files[0].Hash)
	if found, ok, _ := In(t.Context(), dir, commit, "shop"); ok {
		t.Errorf("the icon of a template is taken: %s", found.Path)
	}
}
