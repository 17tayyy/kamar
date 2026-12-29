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

// readmeWith is a README with this under its title, and something else it works with.
func readmeWith(image string) []byte {
	return []byte("# Shop\n\nSells hats.\n\n## Works with\n\n" + image + "\n")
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
		"not Apple's, X's nor Chrome's": {map[string][]byte{
			"public/favicon.ico": icon(t, 48, 48), "src/apple-logo.svg": []byte(shape), "src/x-logo.svg": []byte(shape), "src/android-logo.svg": []byte(shape),
			"src/chrome-icon.svg": []byte(shape), "src/apple-icon.svg": []byte(shape), "src/logo-x.png": icon(t, 256, 256), "src/apple-logo.png": icon(t, 256, 256),
			"src/android-icon.png": icon(t, 256, 256), "src/mac-logo.png": icon(t, 256, 256), "src/ios-icon.svg": []byte(shape),
		}, "public/favicon.ico"},
		"nor with nothing else":                 {map[string][]byte{"src/apple-logo.svg": []byte(shape), "src/x-logo.svg": []byte(shape)}, ""},
		"the icon of the app for Apple":         {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "public/apple-touch-icon.png": icon(t, 180, 180)}, "public/apple-touch-icon.png"},
		"with its size":                         {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "public/apple-touch-icon-180x180-precomposed.png": icon(t, 180, 180)}, "public/apple-touch-icon-180x180-precomposed.png"},
		"as a page has it":                      {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "app/apple-icon.png": icon(t, 180, 180)}, "app/apple-icon.png"},
		"for Android":                           {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "public/android-chrome-192x192.png": icon(t, 192, 192)}, "public/android-chrome-192x192.png"},
		"for Android, by its size":              {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "public/android-icon-192x192.png": icon(t, 192, 192)}, "public/android-icon-192x192.png"},
		"for a computer":                        {map[string][]byte{"public/favicon.ico": icon(t, 48, 48), "build/icon-mac.png": icon(t, 512, 512)}, "build/icon-mac.png"},
		"not one in a folder of icons":          {map[string][]byte{"README.md": readmeWith("![Docker](docs/icons/docker.svg)"), "docs/icons/docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"nor by its tag":                        {map[string][]byte{"README.md": readmeWith(`<img class="icon" src="docs/logos/docker.svg" alt="Docker">`), "docs/logos/docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"not the logo of what it works with":    {map[string][]byte{"README.md": readmeWith("![Docker logo](docs/docker.svg) ![](docs/slack-logo.svg)"), "docs/docker.svg": []byte(shape), "docs/slack-logo.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"its own under another heading":         {map[string][]byte{"README.md": readmeWith("![The logo of Shop](docs/art/hat.svg)"), "docs/art/hat.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "docs/art/hat.svg"},
		"that of its README by its file":        {map[string][]byte{"README.md": []byte("<h1><img src='docs/hats-logo.svg' alt='Hats &amp; more'></h1>\n\n## Install"), "docs/hats-logo.svg": []byte(shape)}, "docs/hats-logo.svg"},
		"that of its README by a name it lacks": {map[string][]byte{"README.md": []byte("# Shop\n![Hats and more logo](docs/art/hat.svg)\n## Install"), "docs/art/hat.svg": []byte(shape)}, "docs/art/hat.svg"},
		"its own in a folder of logos":          {map[string][]byte{"README.md": []byte("# Shop\n\n![Shop](assets/logo/shop.svg)\n\n## Install"), "assets/logo/shop.svg": []byte(shape)}, "assets/logo/shop.svg"},
		"by its text alone":                     {map[string][]byte{"README.md": readmeWith("![Shop](assets/logo/hat.svg)"), "assets/logo/hat.svg": []byte(shape)}, "assets/logo/hat.svg"},
		"by its file alone":                     {map[string][]byte{"README.md": readmeWith("![Hats and more](assets/icons/shop-dark.svg)"), "assets/icons/shop-dark.svg": []byte(shape)}, "assets/icons/shop-dark.svg"},
		"with nothing but its folder":           {map[string][]byte{"README.md": []byte("<img src='assets/logo/light.svg'>\n\n# Shop"), "assets/logo/light.svg": []byte(shape)}, "assets/logo/light.svg"},
		"by the name its README has":            {map[string][]byte{"README.md": []byte("<h1 align='center'>\n<img src='x.png'> Hats &amp; more: sold with Docker</h1>\n<img src='assets/logo/hats.svg' alt='Hats &amp; more'>\n<img src='docs/icons/docker.svg' alt='Docker'>"), "assets/logo/hats.svg": []byte(shape), "docs/icons/docker.svg": []byte(shape)}, "assets/logo/hats.svg"},
		"not another's under its title":         {map[string][]byte{"README.md": []byte("# Shop\n\n![Docker](docs/icons/docker.svg)"), "docs/icons/docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"not another's that says icon":          {map[string][]byte{"README.md": readmeWith("![icon](docs/icons/docker.svg)"), "docs/icons/docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"nor that says logo in its tag":         {map[string][]byte{"README.md": readmeWith(`<img alt="The logo" src="docs/icons/docker.svg">`), "docs/icons/docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"nor with a file of the two":            {map[string][]byte{"README.md": readmeWith("![logo](docs/icons/shop-docker.svg)"), "docs/icons/shop-docker.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"not of a word of its title":            {map[string][]byte{"README.md": []byte("# Slack notifier\n\n## Works with\n\n![Slack](docs/icons/slack.svg)"), "docs/icons/slack.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"nor when it says logo":                 {map[string][]byte{"README.md": []byte("# Slack notifier for teams\n\n## Works with\n\n![Slack logo](docs/slack.svg) ![logo](docs/icons/slack.svg)"), "docs/slack.svg": []byte(shape), "docs/icons/slack.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"nor under its title":                   {map[string][]byte{"README.md": []byte("# Slack notifier\n\n![Slack](docs/icons/slack.svg)"), "docs/icons/slack.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "public/favicon.ico"},
		"of its whole title":                    {map[string][]byte{"README.md": []byte("# The Slack notifier\n\n## Works with\n\n![Slack notifier](docs/logos/bell.svg)"), "docs/logos/bell.svg": []byte(shape), "public/favicon.ico": icon(t, 48, 48)}, "docs/logos/bell.svg"},
		"of its title as one word":              {map[string][]byte{"README.md": []byte("# Slack notifier\n\n## Works with\n\n![](docs/logos/slacknotifier-dark.svg)"), "docs/logos/slacknotifier-dark.svg": []byte(shape)}, "docs/logos/slacknotifier-dark.svg"},
		"with the small words of its title":     {map[string][]byte{"README.md": []byte("# The Shop\n\n<img src=\"assets/logo/theshop.svg\">\n\n## Install"), "assets/logo/theshop.svg": []byte(shape)}, "assets/logo/theshop.svg"},
		"not that of its tests":                 {map[string][]byte{"testdata/logo.svg": []byte(shape), "node_modules/x/logo.svg": []byte(shape)}, ""},
		"none":                                  {map[string][]byte{"main.go": []byte("package main")}, ""},
	} {
		dir, commit := repoWith(t, c.files)
		found, ok, err := In(t.Context(), dir, commit, "shop")
		if err != nil || ok != (c.want != "") || found.Path != c.want {
			t.Errorf("%s: %q, %v, %v", name, found.Path, ok, err)
		}
	}
}

func TestTheNameOfAProjectIsAlsoWrittenAsOneWord(t *testing.T) {
	of := namesOf("My-Shop")
	for file, want := range map[string]int{"myshop-logo.svg": 1, "my-shop-logo.svg": 1, "logo-shop.svg": 1, "bookshop-logo.svg": 0} {
		if kind, _ := kindOf(file, of); kind != want {
			t.Errorf("%s is %d", file, kind)
		}
	}
}

func TestAnImageIsOfTheProjectByItsWholeName(t *testing.T) {
	for _, c := range []struct {
		text, name string
		own, other bool
	}{
		{"theshop", "the-shop", true, false},
		{"the_shop", "the-shop", true, false},
		{"The Shop's logo", "the-shop", true, false},
		{"shop-dark", "The Shop", true, false},
		{"houseofcards", "house-of-cards", true, false},
		{"house-of-cards", "House of Cards", true, false},
		{"housecards", "house-of-cards", true, false},
		{"theproject", "the-project", true, false},
		{"cards", "house-of-cards", false, true},
		{"theshop docker", "the-shop", true, true},
		{"logo", "the-shop", false, false},
		{"", "", false, false},
	} {
		if own, other := whose(c.text, []string{c.name}); own != c.own || other != c.other {
			t.Errorf("%q in %q: own %v, other %v", c.text, c.name, own, other)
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
