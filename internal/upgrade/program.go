package upgrade

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

// programLimit is how long bringing the kamar of another system from a release may take.
const programLimit = 10 * time.Minute

// NoProgram is that kamar's server has no kamar for a platform, nor a release to bring it from, and why.
type NoProgram struct{ Platform, Why string }

func (e NoProgram) Error() string {
	return "kamar's server has no kamar for " + e.Platform + ": " + e.Why
}

// Program is the path of the kamar of this version for platform, another than the server's, for the user's computers.
// It is in the dist folder when a deploy or an update brought it there. A kamar that install.sh put here came alone:
// Program downloads the others from the same release, checked as an update is, and keeps them for that version.
func (u *Updater) Program(ctx context.Context, platform string) (string, error) {
	name := "kamar-" + strings.Replace(platform, "/", "-", 1)
	dist := filepath.Join(u.Data, "dist", name)
	_, err := os.Stat(dist)
	inDist := err == nil
	if !IsRelease(u.Version) {
		if inDist {
			return dist, nil
		}
		return "", NoProgram{platform, fmt.Sprintf("it runs kamar %s, not a release to bring it from. In kamar's repository, "+
			"make dist builds it: put it on the server as %s", u.Version, dist)}
	}
	// After install.sh puts another release over one that updated itself, dist/ is still of the one before.
	if st, err := loadState(u.Data); inDist && err == nil && (st.Installed == u.Version || st.Trying != nil && st.Trying.Version == u.Version) {
		return dist, nil
	}
	// Whoever asked may give up, as when its connection ends: the download goes on, for when it asks again.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), programLimit)
	defer cancel()
	path, err := u.releaseProgram(ctx, platform, name)
	if err != nil && inDist {
		u.once(fmt.Sprintf("kamar gives %s the kamar in %s, as it could not bring that of %s: %v", platform, dist, u.Version, err), false)
		return dist, nil
	}
	return path, err
}

func (u *Updater) releaseProgram(ctx context.Context, platform, name string) (string, error) {
	u.programs.Lock()
	defer u.programs.Unlock()
	root := filepath.Join(u.Data, "releases")
	path := filepath.Join(root, u.Version, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	failed := func(err error) error {
		return fmt.Errorf("kamar's server could not bring kamar %s for %s: %w", u.Version, platform, err)
	}
	from, _ := u.Settings().From()
	owner, repo, _ := strings.Cut(from, "/")
	r := github.Repo{Owner: owner, Name: repo}
	c, err := u.client(ctx, r, true)
	if err != nil {
		return "", failed(err)
	}
	rel, ok, err := c.ReleaseAt(ctx, r, u.Version)
	if err != nil {
		return "", failed(err)
	}
	if !ok {
		return "", NoProgram{platform, fmt.Sprintf("GitHub shows it no release %s of %s to bring it from: it is not published, or the "+
			"repository is private and kamar's server has no token that reaches it", u.Version, r)}
	}
	b := &Candidate{Version: u.Version, repo: r, files: map[string]github.Asset{}}
	for _, a := range rel.Assets {
		if a.URL != "" {
			b.files[a.Name] = a
		}
	}
	if b.files[name].URL == "" || b.files[sumsName].URL == "" || b.files[signatureName].URL == "" {
		return "", NoProgram{platform, fmt.Sprintf("the release %s of %s lacks %s, %s or %s", u.Version, r, name, sumsName, signatureName)}
	}
	sums, err := u.releaseSums(ctx, b)
	if err != nil {
		return "", failed(err)
	}
	if sums[name] == "" {
		return "", failed(fmt.Errorf("%w: its SHA256SUMS does not name %s", errBad, name))
	}
	tmp := filepath.Join(root, u.Version, "."+name+".new")
	defer os.Remove(tmp)
	if err := u.downloadProgram(ctx, b, name, sums[name], tmp); err != nil {
		return "", failed(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", failed(err)
	}
	u.say(fmt.Sprintf("brought kamar %s for %s from its release, for your computers", u.Version, platform))
	// Those of the versions before go.
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if e.Name() != u.Version {
				_ = os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
	}
	return path, nil
}
