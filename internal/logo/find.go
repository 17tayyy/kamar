package logo

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"html"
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
	of := namesOf(name)
	inReadme := readmeLogos(files, read, name)
	type candidate struct {
		repo.File
		rank Rank
	}
	var all []candidate
	for _, f := range files {
		kind, variant := kindOf(f.Path, of)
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
	// plainWord are the words that go in the name of a logo without saying it is of anything else.
	plainWord = set("app touch precomposed web manifest any main mark light color colour square round symbol large big full brand ic default source master")
	// platformIcon and platformImage are what the icon of an app is called for a platform, by the words of its name, the second
	// only when it is not an SVG. Anywhere else the platform is what the logo is of, as in apple-logo.svg.
	platformIcon  = regexp.MustCompile(`-(apple-touch-icon|android-chrome)-`)
	platformImage = regexp.MustCompile(`-((apple|ios|mac|win)-(app-)?icon|icon-(ios|mac|win)|android-icon-\d+x\d+)-`)
)

// kindOf says what logo a file of a project is by its name, and 0 when it is none: one that names something else, as
// logo-github.svg, is of what it names.
func kindOf(file string, of []string) (kind int, variant bool) {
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
	called := "-" + strings.Join(words(strings.TrimSuffix(path.Base(low), ext)), "-") + "-"
	called = platformIcon.ReplaceAllString(called, "-appicon-")
	if ext != ".svg" {
		called = platformImage.ReplaceAllString(called, "-appicon-")
	}
	kind, variant, other := saidBy(called, of)
	if other {
		return 0, false
	}
	return kind, variant
}

// namesOf are the words that name a project, also written as one.
func namesOf(name string) []string {
	of := words(strings.ToLower(name))
	return append(of, strings.Join(of, ""))
}

// saidBy is what a text calls an image: what kind of logo, whether a variant, and whether of something these words do not name.
func saidBy(text string, of []string) (kind int, variant, other bool) {
	for _, w := range words(strings.ToLower(text)) {
		switch {
		case mainWords[w] > 0:
			kind = max(kind, mainWords[w])
		case variants[w]:
			variant = true
		case !plainWord[w] && !sizeWord.MatchString(w) && !slices.Contains(of, w):
			other = true
		}
	}
	return kind, variant, other
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

var (
	readmeName = regexp.MustCompile(`(?i)^readme(\.(md|markdown|mdx|rst|txt))?$`)
	mdImage    = regexp.MustCompile(`!\[([^\]]*)\]\(\s*<?([^)\s>]+)`)
	htmlImage  = regexp.MustCompile(`(?is)<img\s[^>]*>`)
	imageSrc   = regexp.MustCompile(`(?is)\ssrc\s*=\s*["']([^"']+)["']`)
	imageAlt   = regexp.MustCompile(`(?is)\salt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	heading    = regexp.MustCompile(`(?im)^ {0,3}#{1,6}\s|<h[1-6][\s>]`)
	smallWord  = regexp.MustCompile(`(?i)\b(the|a|of|for|our|project|official)\b|['’]s\b`)
	htmlTag    = regexp.MustCompile(`<[^>]*>`)
	// titleRest is where the name in a title ends and what it does starts, which may name others.
	titleRest = regexp.MustCompile(`(?i)[:|,(–—]|\s-\s|\s(for|with|in|on|by|to)\s`)
	saysLogo  = regexp.MustCompile(`(?i)logo|icon`)
	saysBadge = regexp.MustCompile(`(?i)badge|shield|status|coverage`)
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

// titled is the name a README gives in its first heading, which is how text starts.
func titled(text string) string {
	end := "\n"
	if text[0] == '<' {
		end = "</h"
	}
	text, _, _ = strings.Cut(strings.ToLower(text), end)
	text = html.UnescapeString(htmlTag.ReplaceAllString(mdImage.ReplaceAllString(text, " "), " "))
	return titleRest.Split(text, 2)[0]
}

// whose says whether a text has the whole of one of the names of a project, and whether it names anything else: with only a
// word of it, as Slack in "Slack notifier", it names something else. Small words may be missing, also from a name written as
// one word.
func whose(text string, names []string) (own, other bool) {
	bare := func(s string) []string { return words(strings.ToLower(smallWord.ReplaceAllString(s, " "))) }
	said, of := bare(text), []string{}
	for _, name := range names {
		all, whole := bare(name), namesOf(name)
		one := strings.Join(all, "")
		if slices.Contains(said, whole[len(whole)-1]) || one != "" &&
			(slices.Contains(said, one) || !slices.ContainsFunc(all, func(w string) bool { return !slices.Contains(said, w) })) {
			own, of = true, append(append(of, whole...), one)
		}
	}
	_, _, other = saidBy(strings.Join(said, " "), of)
	return own, other
}

// ofReadme says that a README shows a file as the logo of its project: its text, its name or its folder say it is one. At the
// top of the README the first two are enough. Past it, where it shows what it works with, and for one that only its folder
// says, as it may have those of others, the image names the project and nothing else, or nothing at all.
func ofReadme(alt, file string, names []string, top bool) bool {
	base := strings.TrimSuffix(path.Base(file), path.Ext(file))
	said := saysLogo.MatchString(alt + " " + base)
	if !said && !saysLogo.MatchString(path.Dir(file)) || saysBadge.MatchString(alt+" "+file) {
		return false
	}
	ownText, otherText := whose(alt, names)
	ownName, otherName := whose(base, names)
	return said && top || ownText && !otherText || ownName && !otherName || (said || top) && !otherText && !otherName
}

// readmeLogos are the files of the repository its README shows as its logo. Its top goes up to the second heading.
func readmeLogos(files []repo.File, read func(repo.File) []byte, name string) map[string]bool {
	out := map[string]bool{}
	i := slices.IndexFunc(files, func(f repo.File) bool { return readmeName.MatchString(f.Path) && f.Size < mostBytes })
	if i < 0 {
		return out
	}
	text := string(read(files[i]))
	names, top := []string{name}, len(text)
	h := heading.FindAllStringIndex(text, 2)
	if len(h) > 0 {
		names = append(names, titled(strings.TrimSpace(text[h[0][0]:])))
	}
	if len(h) == 2 {
		top = h[1][0]
	}
	add := func(at int, alt, src string) {
		src, _, _ = strings.Cut(src, "?")
		src, _, _ = strings.Cut(src, "#")
		file := strings.TrimPrefix(path.Clean("/"+src), "/")
		if strings.Contains(src, "://") {
			// A whole address of a file of the repository ends in its path.
			file = ""
			for _, f := range files {
				if len(f.Path) > len(file) && strings.HasSuffix(src, "/"+f.Path) {
					file = f.Path
				}
			}
			if !strings.Contains(file, "/") {
				return
			}
		}
		if ofReadme(html.UnescapeString(alt), file, names, at < top) {
			out[file] = true
		}
	}
	for _, m := range mdImage.FindAllStringSubmatchIndex(text, -1) {
		add(m[0], text[m[2]:m[3]], text[m[4]:m[5]])
	}
	for _, m := range htmlImage.FindAllStringIndex(text, -1) {
		tag, alt := text[m[0]:m[1]], ""
		if a := imageAlt.FindStringSubmatch(tag); a != nil {
			alt = a[1] + a[2]
		}
		if src := imageSrc.FindStringSubmatch(tag); src != nil {
			add(m[0], alt, src[1])
		}
	}
	return out
}
