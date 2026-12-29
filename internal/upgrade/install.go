package upgrade

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// maxArtifact is the largest zip of a build kamar downloads.
const maxArtifact = 2 << 30

// errBad is a build that will not get better by trying again, such as one whose sums do not match.
var errBad = errors.New("bad build")

// stage downloads c into update/<version> of the data folder, checks every file against its SHA256SUMS, whose signature
// it checks first when c is a release, and that its kamar says it is of c's version, and returns the folder.
func (u *Updater) stage(ctx context.Context, c *Candidate) (string, error) {
	root := filepath.Join(u.Data, "update")
	if err := os.RemoveAll(root); err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	dir := filepath.Join(root, c.Version)
	stage := u.stageBuild
	if c.files != nil {
		stage = u.stageRelease
	}
	if err := stage(ctx, c, dir); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, ServerBinary())
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("%w: %s has no %s", errBad, c.name(), ServerBinary())
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		return "", err
	}
	if got := VersionOf(ctx, bin); got != c.Version {
		return "", fmt.Errorf("%w: its kamar says it is %q, not kamar %s", errBad, got, c.Version)
	}
	return dir, nil
}

// stageBuild downloads c's zip and unpacks it in dir.
func (u *Updater) stageBuild(ctx context.Context, c *Candidate, dir string) error {
	zipPath := filepath.Join(filepath.Dir(dir), "build.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer os.Remove(zipPath)
	err = u.download(ctx, c, f, func(client github.Client) error {
		if c.Asset.URL != "" {
			return client.DownloadAsset(ctx, c.Asset, f, maxArtifact)
		}
		return client.DownloadArtifact(ctx, c.Artifact, f, maxArtifact)
	})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return unpack(zipPath, dir)
}

// download has get write to f, from its start each time withClient calls it.
func (u *Updater) download(ctx context.Context, c *Candidate, f *os.File, get func(github.Client) error) error {
	return u.withClient(ctx, c, func(client github.Client) error {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := f.Truncate(0); err != nil {
			return err
		}
		return get(client)
	})
}

// withClient calls get with a client asked for now, as the token of the search may have expired since, and with
// another once more when GitHub answers 401.
func (u *Updater) withClient(ctx context.Context, c *Candidate, get func(github.Client) error) error {
	var err error
	for try := 0; try < 2; try++ {
		var client github.Client
		client, err = u.client(ctx, c.repo, c.files != nil)
		if err != nil {
			return err
		}
		err = get(client)
		var de *github.DownloadError
		if !errors.As(err, &de) || de.Status != http.StatusUnauthorized {
			return err
		}
	}
	return err
}

// client asks for a client that reaches r, with the channel the settings leave out said, or that of the releases when it
// is for one.
func (u *Updater) client(ctx context.Context, r github.Repo, release bool) (github.Client, error) {
	s := u.Settings()
	s.Channel = u.Channel()
	if release {
		s.Channel = config.UpdateReleases
	}
	return u.Client(ctx, s, r)
}

// ServerBinary is the name of the server's program in a build, for this platform.
func ServerBinary() string { return "kamar-" + runtime.GOOS + "-" + runtime.GOARCH }

// VersionOf is what kamar version prints for the kamar at exe, without "kamar ", or "" when it says nothing else.
func VersionOf(ctx context.Context, exe string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").Output()
	if err != nil {
		return ""
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "kamar ")
	if !ok {
		return ""
	}
	return v
}

// unpack writes the files of the zip at zipPath under dir, after checking each against the zip's SHA256SUMS: every
// file must be listed there with its sum, and every file listed must be in the zip.
func unpack(zipPath, dir string) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("%w: the build is not a zip: %v", errBad, err)
	}
	defer z.Close()
	sums := map[string]string{}
	var files []*zip.File
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Clean(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%w: the build has a file outside it, %q", errBad, f.Name)
		}
		if name == "SHA256SUMS" {
			if sums, err = readSums(f); err != nil {
				return err
			}
			continue
		}
		files = append(files, f)
	}
	if len(sums) == 0 {
		return fmt.Errorf("%w: the build has no SHA256SUMS", errBad)
	}
	seen := map[string]bool{}
	for _, f := range files {
		name := path.Clean(f.Name)
		want, ok := sums[name]
		if !ok {
			return fmt.Errorf("%w: %s is not in SHA256SUMS", errBad, name)
		}
		got, err := extract(f, filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%w: the sum of %s does not match SHA256SUMS", errBad, name)
		}
		seen[name] = true
	}
	for name := range sums {
		if !seen[name] {
			return fmt.Errorf("%w: SHA256SUMS lists %s, which the build lacks", errBad, name)
		}
	}
	return nil
}

func readSums(f *zip.File) (map[string]string, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return parseSums(io.LimitReader(r, maxSums))
}

func parseSums(r io.Reader) (map[string]string, error) {
	sums := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		sum, name, ok := strings.Cut(line, " ")
		name = path.Clean(strings.TrimPrefix(strings.TrimLeft(name, " "), "*"))
		if !ok || len(sum) != 64 || !filepath.IsLocal(name) {
			return nil, fmt.Errorf("%w: SHA256SUMS has a line kamar does not read: %q", errBad, line)
		}
		sums[name] = strings.ToLower(sum)
	}
	return sums, sc.Err()
}

func extract(f *zip.File, to string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	r, err := f.Open()
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", errBad, f.Name, err)
	}
	defer r.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), io.LimitReader(r, maxArtifact))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", errBad, f.Name, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// putDist puts the programs of the build's dist/ in the dist folder of kamar's data, which the user's computers
// download, keeping the old ones in dist.prev.
func (u *Updater) putDist(staged string) error {
	from := filepath.Join(staged, "dist")
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dist := filepath.Join(u.Data, "dist")
	next, prev := dist+".new", dist+".prev"
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	if err := os.MkdirAll(next, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if err := copyFile(filepath.Join(from, e.Name()), filepath.Join(next, e.Name())); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(prev); err != nil {
		return err
	}
	if err := os.Rename(dist, prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(next, dist)
}

// restoreDist puts back the dist folder putDist kept, if it kept one.
func (u *Updater) restoreDist() error {
	dist := filepath.Join(u.Data, "dist")
	if _, err := os.Stat(dist + ".prev"); err != nil {
		return nil
	}
	if err := os.RemoveAll(dist); err != nil {
		return err
	}
	return os.Rename(dist+".prev", dist)
}

// putBinary puts the build's kamar in place of Exe in one rename, keeping the one it replaces as Exe.prev.
func (u *Updater) putBinary(staged string) error {
	tmp, err := os.CreateTemp(filepath.Dir(u.Exe), ".kamar-*.new")
	if err != nil {
		return err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := copyFile(filepath.Join(staged, ServerBinary()), tmp.Name()); err != nil {
		return err
	}
	prev := u.Exe + ".prev"
	if err := os.Remove(prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Link(u.Exe, prev); err != nil {
		if err := copyFile(u.Exe, prev); err != nil {
			return fmt.Errorf("keeping %s as %s: %w", u.Exe, prev, err)
		}
	}
	return os.Rename(tmp.Name(), u.Exe)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(to, 0o755)
	}
	return err
}

// writable says whether kamar may put files where its program is, which putBinary needs.
func writable(exe string) bool {
	f, err := os.CreateTemp(filepath.Dir(exe), ".kamar-check-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}
