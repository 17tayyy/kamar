package logo

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/17tayyy/kamar/internal/repo"
)

//go:embed templates.txt
var templateList string

// templates are the icons that come with a template, by the hash git gives them.
var templates = func() map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(templateList, "\n") {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			out[line] = true
		}
	}
	return out
}()

const (
	// mostRead is the most images kamar reads of a repository, those with the best names first, and mostBytes the most one
	// of them takes: the icon an app is published with is larger than what the user may upload.
	mostRead  = 40
	mostBytes = 4 << 20
)

// Found is a logo a repository has, with what says whether another is better.
type Found struct {
	Logo Logo   `json:"-"`
	Path string `json:"path"`
	Rank Rank   `json:"rank"`
}

// Rank is how good a logo of a repository is.
type Rank struct {
	Square bool `json:"square"`
	// Variant is one made for a place of its own, such as the one of a dark page.
	Variant bool `json:"variant,omitempty"`
	Side    int  `json:"side"`
	// Kind is 3 for the icon of an app, 2 for a favicon and 1 for a logo.
	Kind int `json:"kind"`
}

// Compare says which of two is better, the best first: the squarest, then the largest.
func (r Rank) Compare(o Rank) int {
	no := func(b bool) int {
		if b {
			return 0
		}
		return 1
	}
	return cmp.Or(no(r.Square)-no(o.Square), no(!r.Variant)-no(!o.Variant), o.Side-r.Side, o.Kind-r.Kind)
}

// In looks for the logo of a repository, called name, in what its commit has at dir: the icon of its app, its favicon or
// the logo of its README. It leaves out those of a template, the long ones and the badges.
func In(ctx context.Context, dir, commit, name string) (Found, bool, error) {
	files, err := repo.Files(ctx, dir, commit)
	if err != nil {
		return Found{}, false, err
	}
	read := func(f repo.File) []byte {
		data, _ := repo.Content(ctx, dir, f.Hash)
		return data
	}
	inReadme := readmeLogos(files, read)
	type candidate struct {
		repo.File
		rank Rank
	}
	var all []candidate
	for _, f := range files {
		kind, variant := kindOf(f.Path, name)
		if kind == 0 && inReadme[f.Path] {
			kind = 1
		}
		if kind == 0 || templates[f.Hash] || f.Size == 0 || f.Size > mostBytes {
			continue
		}
		all = append(all, candidate{f, Rank{Kind: kind, Variant: variant}})
	}
	slices.SortFunc(all, func(a, b candidate) int {
		return cmp.Or(a.rank.Compare(b.rank), strings.Count(a.Path, "/")-strings.Count(b.Path, "/"), strings.Compare(a.Path, b.Path))
	})
	var best Found
	ok := false
	for _, c := range all[:min(len(all), mostRead)] {
		if ctx.Err() != nil {
			return Found{}, false, ctx.Err()
		}
		data := read(c.File)
		if ofTemplate(data) {
			continue
		}
		l, err := Read(data)
		if err != nil {
			continue
		}
		short, long := min(l.Width, l.Height), max(l.Width, l.Height)
		if 4*short < 3*long {
			continue
		}
		c.rank.Square, c.rank.Side = 20*short >= 19*long, min(short, side)
		if l.Ext == "svg" {
			c.rank.Side = side
		}
		if !ok || c.rank.Compare(best.Rank) < 0 {
			best, ok = Found{Logo: l, Path: c.Path, Rank: c.rank}, true
		}
	}
	return best, ok, nil
}

// ofTemplate says an SVG is the logo Vite or React start a project with, also when it was formatted again.
func ofTemplate(data []byte) bool {
	low := bytes.ToLower(data)
	if !bytes.Contains(low, []byte("<svg")) {
		return false
	}
	return bytes.Contains(low, []byte("#41d1ff")) && bytes.Contains(low, []byte("#bd34fe")) ||
		bytes.Contains(low, []byte("#61dafb")) && bytes.Contains(low, []byte("ellipse"))
}

// aside are the folders whose images are not of the repository's own, or are of its tests and examples.
var aside = set("node_modules vendor third_party testdata test tests __tests__ __mocks__ fixtures e2e example examples dist .next .nuxt .svelte-kit pods templates template storybook")

var (
	imageExt  = set(".png .svg .ico .webp .jpg .jpeg")
	mainWords = map[string]int{"icon": 3, "appicon": 3, "launcher": 3, "pwa": 3, "favicon": 2, "logo": 1, "logomark": 1, "brandmark": 1}
	variants  = set("dark white mono monochrome small tray maskable foreground background inverted notification")
	sizeWord  = regexp.MustCompile(`^\d+(x\d+)?$`)
	// plain are the words that go in the name of a logo without saying it is of anything else.
	plainWord = set("app apple touch precomposed android chrome web manifest any main mark light color colour square round symbol large big full brand ic default source master ios mac win x")
)

// kindOf says what logo a file is by its name, and 0 when it is none: one that names something else, as logo-github.svg, is
// of what it names.
func kindOf(file, name string) (kind int, variant bool) {
	low := strings.ToLower(file)
	ext := path.Ext(low)
	if !imageExt[ext] {
		return 0, false
	}
	folders := strings.Split(path.Dir(low), "/")
	if slices.ContainsFunc(folders, func(f string) bool { return aside[f] }) {
		return 0, false
	}
	if strings.HasSuffix(path.Dir(low), ".appiconset") {
		return 3, false
	}
	of := words(strings.ToLower(name))
	for _, w := range words(strings.TrimSuffix(path.Base(low), ext)) {
		switch {
		case mainWords[w] > 0:
			kind = max(kind, mainWords[w])
		case variants[w]:
			variant = true
		case !plainWord[w] && !sizeWord.MatchString(w) && !slices.Contains(of, w):
			return 0, false
		}
	}
	return kind, variant
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

var (
	readmeName = regexp.MustCompile(`(?i)^readme(\.(md|markdown|mdx|rst|txt))?$`)
	mdImage    = regexp.MustCompile(`!\[([^\]]*)\]\(\s*<?([^)\s>]+)`)
	htmlImage  = regexp.MustCompile(`(?is)<img\s[^>]*>`)
	imageSrc   = regexp.MustCompile(`(?is)\ssrc\s*=\s*["']([^"']+)["']`)
	saysLogo   = regexp.MustCompile(`(?i)logo|icon`)
	saysBadge  = regexp.MustCompile(`(?i)badge|shield|status|coverage`)
)

// Readme is what the README at the root of a commit says.
func Readme(ctx context.Context, dir, commit string) string {
	files, err := repo.Files(ctx, dir, commit)
	if err != nil {
		return ""
	}
	for _, f := range files {
		if readmeName.MatchString(f.Path) {
			data, _ := repo.Content(ctx, dir, f.Hash)
			return string(data)
		}
	}
	return ""
}

// readmeLogos are the files of the repository its README shows as its logo, by what it calls them.
func readmeLogos(files []repo.File, read func(repo.File) []byte) map[string]bool {
	out := map[string]bool{}
	i := slices.IndexFunc(files, func(f repo.File) bool { return readmeName.MatchString(f.Path) && f.Size < mostBytes })
	if i < 0 {
		return out
	}
	text := string(read(files[i]))
	add := func(says, src string) {
		if !saysLogo.MatchString(says+" "+src) || saysBadge.MatchString(says+" "+src) {
			return
		}
		src, _, _ = strings.Cut(src, "?")
		src, _, _ = strings.Cut(src, "#")
		if !strings.Contains(src, "://") {
			out[strings.TrimPrefix(path.Clean("/"+src), "/")] = true
			return
		}
		// A whole address of a file of the repository ends in its path.
		long := ""
		for _, f := range files {
			if len(f.Path) > len(long) && strings.HasSuffix(src, "/"+f.Path) {
				long = f.Path
			}
		}
		if strings.Contains(long, "/") {
			out[long] = true
		}
	}
	for _, m := range mdImage.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2])
	}
	for _, tag := range htmlImage.FindAllString(text, -1) {
		if m := imageSrc.FindStringSubmatch(tag); m != nil {
			add(tag, m[1])
		}
	}
	return out
}
