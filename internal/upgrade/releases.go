package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// Platforms are the systems release.yml publishes kamar for.
var Platforms = []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"}

const (
	sumsName      = "SHA256SUMS"
	signatureName = "SHA256SUMS.sigstore.json"
	// maxSums is the largest SHA256SUMS or signature kamar downloads.
	maxSums = 1 << 20
)

// programName is the name of the kamar of a platform in a release.
var programName = regexp.MustCompile(`^kamar-(linux|darwin)-(amd64|arm64)$`)

// IsRelease says whether version is a release's, such as v1.2.0, and not that of a build of a commit.
func IsRelease(version string) bool { return semver.IsValid(version) }

// Channel is what kamar updates itself from: what update.channel says or, left out, where the kamar that runs came
// from. One from a release takes the releases. A build of main, a kamar that updated itself to one, or an
// update.branch, goes on with the builds, as they did before there was a channel to choose.
func (u *Updater) Channel() string { return u.ChannelOf(u.Settings()) }

// ChannelOf is Channel with the settings s.
func (u *Updater) ChannelOf(s config.Update) string {
	st, _ := loadState(u.Data)
	return channel(s, u.Version, st)
}

func channel(s config.Update, version string, st State) string {
	installed := st.Installed
	if st.Trying != nil {
		installed = st.Trying.Version
	}
	switch {
	case s.Channel != "":
		return s.Channel
	case s.Branch == "" && IsRelease(version) && (installed == "" || IsRelease(installed)):
		return config.UpdateReleases
	}
	return config.UpdateMain
}

// newestRelease is the newest release v* of r that comes after the kamar that runs and did not fail before, with its
// signature and a kamar for this system, or nil. Prereleases do not count.
func (u *Updater) newestRelease(ctx context.Context, c github.Client, r github.Repo, st State) (*Candidate, error) {
	rels, err := c.Releases(ctx, r)
	if err != nil {
		return nil, err
	}
	var found []*Candidate
	for _, rel := range rels {
		if !strings.HasPrefix(rel.Tag, "v") || !IsRelease(rel.Tag) || rel.Draft || rel.Prerelease || semver.Prerelease(rel.Tag) != "" {
			continue
		}
		b := &Candidate{Version: rel.Tag, repo: r, files: map[string]github.Asset{}}
		for _, a := range rel.Assets {
			if a.URL != "" {
				b.files[a.Name] = a
			}
		}
		b.Asset = b.files[ServerBinary()]
		if b.Asset.URL == "" || b.files[sumsName].URL == "" || b.files[signatureName].URL == "" {
			u.once(fmt.Sprintf("the release %s of %s lacks %s, %s or %s: kamar does not install it", rel.Tag, r, ServerBinary(), sumsName, signatureName), false)
			continue
		}
		found = append(found, b)
	}
	slices.SortStableFunc(found, func(a, b *Candidate) int { return semver.Compare(b.Version, a.Version) })
	for _, b := range found {
		if IsRelease(u.commit()) {
			if semver.Compare(b.Version, u.commit()) <= 0 {
				return nil, nil
			}
		} else if ahead, err := c.Compare(ctx, r, u.commit(), b.Version); err != nil {
			return nil, err
		} else if ahead != "ahead" {
			if ahead == "" {
				u.sayOnce(fmt.Sprintf("%s has no commit %s, the one kamar runs, so kamar does not update itself from it", r, u.commit()))
			}
			// A build of main from after this release waits for the next one: kamar does not go back.
			return nil, nil
		}
		if why, ok := st.Failed[b.Version]; ok {
			u.once(fmt.Sprintf("kamar does not install %s again: %s", b.Version, why), false)
			continue
		}
		return b, nil
	}
	return nil, nil
}

// stageRelease downloads the release c into dir, as a build's zip unpacks: this system's kamar, and in dist/ those of
// the other systems, for the user's computers. It downloads no program before the signature of SHA256SUMS holds.
func (u *Updater) stageRelease(ctx context.Context, c *Candidate, dir string) error {
	want, err := u.releaseSums(ctx, c)
	if err != nil {
		return err
	}
	if want[ServerBinary()] == "" {
		return fmt.Errorf("%w: its SHA256SUMS does not name %s", errBad, ServerBinary())
	}
	for name, sum := range want {
		if !programName.MatchString(name) {
			continue
		}
		to := filepath.Join(dir, "dist", name)
		if name == ServerBinary() {
			to = filepath.Join(dir, name)
		}
		if err := u.downloadProgram(ctx, c, name, sum, to); err != nil {
			return err
		}
	}
	return nil
}

// releaseSums are the sums of the files of the release c, by name, once the signature of its SHA256SUMS holds and it
// says it is of c's version.
func (u *Updater) releaseSums(ctx context.Context, c *Candidate) (map[string]string, error) {
	small := func(name string) ([]byte, error) {
		var b bytes.Buffer
		err := u.withClient(ctx, c, func(client github.Client) error {
			b.Reset()
			return client.DownloadAsset(ctx, c.files[name], &b, maxSums)
		})
		return b.Bytes(), err
	}
	sums, err := small(sumsName)
	if err != nil {
		return nil, err
	}
	signature, err := small(signatureName)
	if err != nil {
		return nil, err
	}
	trusted := u.trusted
	if trusted == nil {
		trusted = u.sigstore
	}
	t, err := trusted(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkSignature(t, c.repo.String(), c.Version, sums, signature); err != nil {
		return nil, err
	}
	// The signature of a release.yml that ran on main does not say the version: the first line of SHA256SUMS does.
	first, rest, _ := strings.Cut(string(sums), "\n")
	if strings.TrimRight(first, "\r") != "# kamar "+c.Version {
		return nil, fmt.Errorf("%w: its SHA256SUMS was signed for another version: its first line is %q, not \"# kamar %s\"", errBad, first, c.Version)
	}
	return parseSums(strings.NewReader(rest))
}

func (u *Updater) downloadProgram(ctx context.Context, c *Candidate, name, sum, to string) error {
	asset, ok := c.files[name]
	if !ok {
		return fmt.Errorf("%w: SHA256SUMS lists %s, which the release lacks", errBad, name)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = u.download(ctx, c, f, func(client github.Client) error {
		h.Reset()
		return client.DownloadAsset(ctx, asset, io.MultiWriter(f, h), maxArtifact)
	})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("%w: the sum of %s does not match SHA256SUMS", errBad, name)
	}
	return nil
}

func thisPlatform() string { return runtime.GOOS + "/" + runtime.GOARCH }
