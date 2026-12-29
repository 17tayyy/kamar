package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	rekor "github.com/sigstore/protobuf-specs/gen/pb-go/rekor/v1"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/tlog"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

const workflow = "https://github.com/17tayyy/kamar/.github/workflows/release.yml@refs/"

// signer stands for Sigstore: it certifies whoever asks, and the updaters of the tests trust it.
type signer struct {
	t  *testing.T
	ca *ca.VirtualSigstore
}

func newSigner(t *testing.T) signer {
	v, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	return signer{t: t, ca: v}
}

// trusted is the trust in s, whose certificates carry no proof of being in a log of certificates.
func (s signer) trusted(context.Context) (trust, error) {
	return trust{material: s.ca, options: []verify.VerifierOption{verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1)}}, nil
}

// sign is what cosign sign-blob --bundle writes for data, signed by who.
func (s signer) sign(who string, data []byte) []byte {
	s.t.Helper()
	e, err := s.ca.Sign(who, issuer, data)
	if err != nil {
		s.t.Fatal(err)
	}
	cert, _ := e.VerificationContent()
	sig, _ := e.SignatureContent()
	entries, _ := e.TlogEntries()
	times, _ := e.Timestamps()
	logged := entries[0].TransparencyLogEntry()
	promise, err := s.ca.RekorSignPayload(tlog.RekorPayload{Body: base64.StdEncoding.EncodeToString(logged.CanonicalizedBody),
		IntegratedTime: logged.IntegratedTime, LogIndex: logged.LogIndex, LogID: hex.EncodeToString(logged.LogId.KeyId)})
	if err != nil {
		s.t.Fatal(err)
	}
	logged.KindVersion = &rekor.KindVersion{Kind: "hashedrekord", Version: "0.0.1"}
	logged.InclusionPromise = &rekor.InclusionPromise{SignedEntryTimestamp: promise}
	sum := sha256.Sum256(data)
	out := &protobundle.Bundle{
		MediaType: "application/vnd.dev.sigstore.bundle+json;version=0.1",
		VerificationMaterial: &protobundle.VerificationMaterial{
			Content: &protobundle.VerificationMaterial_X509CertificateChain{X509CertificateChain: &protocommon.X509CertificateChain{
				Certificates: []*protocommon.X509Certificate{{RawBytes: cert.Certificate().Raw}}}},
			TlogEntries: []*rekor.TransparencyLogEntry{logged},
			TimestampVerificationData: &protobundle.TimestampVerificationData{
				Rfc3161Timestamps: []*protocommon.RFC3161SignedTimestamp{{SignedTimestamp: times[0]}}},
		},
		Content: &protobundle.Bundle_MessageSignature{MessageSignature: &protocommon.MessageSignature{
			MessageDigest: &protocommon.HashOutput{Algorithm: protocommon.HashAlgorithm_SHA2_256, Digest: sum[:]},
			Signature:     sig.Signature()}},
	}
	b, err := protojson.Marshal(out)
	if err != nil {
		s.t.Fatal(err)
	}
	return b
}

// releaseFiles are the files of the release tag, as release.yml publishes them, signed by who.
func releaseFiles(s signer, tag, who string) map[string][]byte {
	files := map[string][]byte{}
	for _, p := range Platforms {
		name := "kamar-" + strings.Replace(p, "/", "-", 1)
		files[name] = []byte(name + " " + tag)
		if name == ServerBinary() {
			files[name] = script(tag)
		}
	}
	return signedFiles(s, tag, who, files)
}

// signedFiles adds to the programs of the release tag their sums, signed by who.
func signedFiles(s signer, tag, who string, files map[string][]byte) map[string][]byte {
	sums := "# kamar " + tag + "\n"
	for _, name := range slices.Sorted(maps.Keys(files)) {
		h := sha256.Sum256(files[name])
		sums += hex.EncodeToString(h[:]) + "  " + name + "\n"
	}
	files[sumsName] = []byte(sums)
	files[signatureName] = s.sign(who, files[sumsName])
	return files
}

// publish adds the release tag with files, the newest of all.
func (g *fakeGitHub) publish(id int64, tag string, prerelease bool, files map[string][]byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rel := github.Release{ID: id, Tag: tag, Target: "main", Prerelease: prerelease, Created: time.Now().Add(time.Duration(id) * time.Minute)}
	n := id * 100
	for name, data := range files {
		n++
		g.zips[fmt.Sprint(n)] = data
		rel.Assets = append(rel.Assets, github.Asset{ID: n, Name: name, Size: int64(len(data)),
			URL: fmt.Sprintf("%s/repos/17tayyy/kamar/releases/assets/%d", g.srv.URL, n)})
	}
	g.releases = append([]github.Release{rel}, g.releases...)
}

// newReleaseRig is kamar serve at the release v1.0.0, with updates on and no channel said.
func newReleaseRig(t *testing.T) (*rig, signer, *Updater) {
	r, s := newRig(t), newSigner(t)
	if err := os.WriteFile(r.exe, script("v1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := r.updater("v1.0.0")
	u.trusted = s.trusted
	return r, s, u
}

// ServerOfARelease is kamar serve at the release v1.0.0 as install.sh leaves it, with its own kamar alone, for the tests
// that join a computer to it. mac is the kamar for a Mac of that release and planted, when not empty, what GitHub gives
// in its place. It also says how many files it downloaded.
func ServerOfARelease(t *testing.T, mac, planted string) (*Updater, func() int) {
	t.Helper()
	r, s, u := newReleaseRig(t)
	if err := os.RemoveAll(filepath.Join(r.data, "dist")); err != nil {
		t.Fatal(err)
	}
	files := signedFiles(s, "v1.0.0", workflow+"tags/v1.0.0", map[string][]byte{ServerBinary(): script("v1.0.0"), "kamar-darwin-arm64": []byte(mac)})
	if planted != "" {
		files["kamar-darwin-arm64"] = []byte(planted)
	}
	r.gh.publish(3, "v1.0.0", false, files)
	return u, r.gh.downloads
}

func TestInstallsTheNewestSignedRelease(t *testing.T) {
	r, s, u := newReleaseRig(t)
	r.gh.publish(3, "v1.10.0", false, releaseFiles(s, "v1.10.0", workflow+"tags/v1.10.0"))
	r.gh.publish(4, "v1.9.1", false, releaseFiles(s, "v1.9.1", workflow+"tags/v1.9.1"))
	r.gh.publish(5, "v2.0.0-rc.1", true, releaseFiles(s, "v2.0.0-rc.1", workflow+"heads/main"))
	r.newRelease(buildZip(t, newSHA[:7], nil))
	c, err := u.Check(context.Background())
	if err != nil || c == nil || c.Version != "v1.10.0" {
		t.Fatalf("Check = %+v, %v; want v1.10.0, not a prerelease nor a build of main", c, err)
	}
	if restarted, err := u.Update(context.Background(), c); !restarted || err != nil {
		t.Fatalf("Update = %v, %v", restarted, err)
	}
	if got := r.exeSays(); got != "v1.10.0" {
		t.Errorf("the program says kamar %q", got)
	}
	for _, p := range Platforms {
		name := "kamar-" + strings.Replace(p, "/", "-", 1)
		want := name + " v1.10.0"
		if name == ServerBinary() {
			want = ""
		}
		if got := r.read("dist/" + name); got != want {
			t.Errorf("dist/%s, for the user's computers = %q, want %q", name, got, want)
		}
	}
	next := r.updater("v1.10.0")
	next.trusted = s.trusted
	if c, err := next.Check(context.Background()); c != nil || err != nil {
		t.Errorf("the new kamar finds %+v, %v to install", c, err)
	}
	if st := next.Status(); st.Channel != config.UpdateReleases {
		t.Errorf("status: %+v", st)
	}
}

func TestDoesNotInstallAReleaseWithABadSignature(t *testing.T) {
	const (
		tag       = "v1.1.0"
		notSigned = "is not of release.yml of 17tayyy/kamar at " + tag
	)
	other := func(t *testing.T) signer { return newSigner(t) }
	for name, c := range map[string]struct {
		who    string
		change func(t *testing.T, s signer, files map[string][]byte)
		why    string
	}{
		"sums changed after signing": {workflow + "tags/" + tag, func(_ *testing.T, _ signer, f map[string][]byte) {
			evil := []byte("#!/bin/sh\necho kamar " + tag + " # not what CI built\n")
			was, is := sha256.Sum256(f[ServerBinary()]), sha256.Sum256(evil)
			f[ServerBinary()] = evil
			f[sumsName] = []byte(strings.Replace(string(f[sumsName]), hex.EncodeToString(was[:]), hex.EncodeToString(is[:]), 1))
		}, notSigned},
		"signed by nobody Sigstore certifies": {workflow + "tags/" + tag, func(t *testing.T, _ signer, f map[string][]byte) {
			f[signatureName] = other(t).sign(workflow+"tags/"+tag, f[sumsName])
		}, notSigned},
		"signed by another repository": {strings.Replace(workflow, "17tayyy", "someone", 1) + "tags/" + tag, nil, notSigned},
		"signed by another workflow":   {strings.Replace(workflow, "release.yml", "ci.yml", 1) + "tags/" + tag, nil, notSigned},
		"signed on another branch":     {workflow + "heads/feature", nil, notSigned},
		"signed at another tag":        {workflow + "tags/v1.0.9", nil, notSigned},
		"the files of another version": {workflow + "heads/main", func(_ *testing.T, s signer, f map[string][]byte) {
			clear(f)
			for name, data := range releaseFiles(s, "v0.9.0", workflow+"heads/main") {
				f[name] = data
			}
		}, "signed for another version"},
		"a signature that is not one": {workflow + "tags/" + tag, func(_ *testing.T, _ signer, f map[string][]byte) {
			f[signatureName] = []byte("{}")
		}, "its signature is not one kamar reads"},
		"a program that is not the signed one": {workflow + "tags/" + tag, func(_ *testing.T, _ signer, f map[string][]byte) {
			f[ServerBinary()] = script(tag + "-changed")
		}, "the sum of " + ServerBinary()},
	} {
		t.Run(name, func(t *testing.T) {
			r, s, u := newReleaseRig(t)
			files := releaseFiles(s, tag, c.who)
			if c.change != nil {
				c.change(t, s, files)
			}
			r.gh.publish(3, tag, false, files)
			found, err := u.Check(context.Background())
			if err != nil || found == nil {
				t.Fatalf("Check = %v, %v", found, err)
			}
			before := r.gh.downloads()
			restarted, err := u.Update(context.Background(), found)
			if restarted || err == nil || !strings.Contains(err.Error(), c.why) {
				t.Fatalf("Update = %v, %v; want it refused for %q", restarted, err, c.why)
			}
			t.Logf("refused: %v", err)
			if n := r.gh.downloads() - before; c.why != "the sum of "+ServerBinary() && n != 2 {
				t.Errorf("it downloaded %d files, not just the sums and their signature", n)
			}
			if got := r.exeSays(); got != "v1.0.0" {
				t.Errorf("the program says kamar %q", got)
			}
			if len(r.restarted()) != 0 {
				t.Error("it restarted")
			}
			if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
				t.Errorf("dist/kamar-darwin-arm64 = %q", got)
			}
			if again, err := u.Check(context.Background()); again != nil || err != nil {
				t.Errorf("it would try it again: %+v, %v", again, err)
			}
		})
	}
}

func TestTriesAReleaseAgainWhenItCannotReachSigstore(t *testing.T) {
	r, s, u := newReleaseRig(t)
	r.gh.publish(3, "v1.1.0", false, releaseFiles(s, "v1.1.0", workflow+"tags/v1.1.0"))
	u.trusted = func(context.Context) (trust, error) { return trust{}, http.ErrHandlerTimeout }
	c, _ := u.Check(context.Background())
	if restarted, err := u.Update(context.Background(), c); restarted || err == nil {
		t.Fatalf("Update = %v, %v; want it to install nothing it cannot check", restarted, err)
	}
	if got := r.exeSays(); got != "v1.0.0" {
		t.Errorf("the program says kamar %q", got)
	}
	u.trusted = s.trusted
	if c, err := u.Check(context.Background()); c == nil || err != nil {
		t.Errorf("Check once Sigstore answers = %v, %v; want v1.1.0 again", c, err)
	}
}

// The files in testdata are of a release of another project, signed as kamar's are: with cosign, without a key, by its
// release.yml at its tag. They try what kamar asks of a real signature, on Sigstore's keys as they were then.
func TestTakesWhatCosignSignsInARelease(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	material, err := root.NewTrustedRootFromJSON(read("trusted_root.json"))
	if err != nil {
		t.Fatal(err)
	}
	public := trust{material: material, options: sigstoreOptions}
	sums, signature := read("checksums.txt"), read("checksums.txt.sigstore.json")
	if err := checkSignature(public, "goreleaser/goreleaser", "v2.20.6", sums, signature); err != nil {
		t.Errorf("a good signature: %v", err)
	}
	for name, err := range map[string]error{
		"another tag":        checkSignature(public, "goreleaser/goreleaser", "v2.20.5", sums, signature),
		"a tag with a dot":   checkSignature(public, "goreleaser/goreleaser", "v2.20.", sums, signature),
		"another repository": checkSignature(public, "17tayyy/kamar", "v2.20.6", sums, signature),
		"changed sums":       checkSignature(public, "goreleaser/goreleaser", "v2.20.6", append(slices.Clone(sums), '\n'), signature),
	} {
		if err == nil {
			t.Errorf("%s: the signature counts", name)
		}
	}
}

func TestChannel(t *testing.T) {
	const commit = "aaaaaaa"
	for _, c := range []struct {
		name    string
		set     config.Update
		version string
		st      State
		want    string
	}{
		{"a release", config.Update{On: true}, "v1.0.0", State{}, config.UpdateReleases},
		{"a release that updated itself to another", config.Update{On: true}, "v1.1.0", State{Installed: "v1.1.0"}, config.UpdateReleases},
		{"a build of main", config.Update{On: true}, commit, State{}, config.UpdateMain},
		{"a build of main, with changes", config.Update{On: true}, commit + "-dirty", State{}, config.UpdateMain},
		{"a release put by hand where kamar followed main", config.Update{On: true}, "v1.1.0", State{Installed: commit}, config.UpdateMain},
		{"a branch", config.Update{On: true, Branch: "main"}, "v1.0.0", State{}, config.UpdateMain},
		{"main chosen", config.Update{On: true, Channel: config.UpdateMain}, "v1.0.0", State{}, config.UpdateMain},
		{"the releases chosen", config.Update{On: true, Channel: config.UpdateReleases}, commit, State{Installed: commit}, config.UpdateReleases},
	} {
		if got := channel(c.set, c.version, c.st); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// A server that updates itself today runs a build of main, with a kamar.yaml that says no channel.
func TestAKamarYAMLOfBeforeTheChannelsGoesOnWithMain(t *testing.T) {
	r, s := newRig(t), newSigner(t)
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte("update:\n  on: true\n  every: 5m\n  api: "+r.gh.srv.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r.settings = c.Update
	r.gh.publish(2, "v9.0.0", false, releaseFiles(s, "v9.0.0", workflow+"tags/v9.0.0"))
	r.gh.mu.Lock()
	r.gh.compare[oldSHA[:7]+"...v9.0.0"] = "ahead"
	r.gh.mu.Unlock()
	r.newRelease(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	u.trusted = s.trusted
	b, err := u.Check(context.Background())
	if err != nil || b == nil || b.Version != newSHA[:7] {
		t.Fatalf("Check = %+v, %v; want the build of main, not the release", b, err)
	}
	if restarted, err := u.Update(context.Background(), b); !restarted || err != nil {
		t.Fatalf("Update = %v, %v", restarted, err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
}

func TestABuildOfMainTakesTheReleasesOnlyForward(t *testing.T) {
	for ahead, want := range map[string]bool{"ahead": true, "behind": false, "diverged": false} {
		r, s := newRig(t), newSigner(t)
		r.settings.Channel = config.UpdateReleases
		r.gh.publish(3, "v1.1.0", false, releaseFiles(s, "v1.1.0", workflow+"tags/v1.1.0"))
		r.gh.mu.Lock()
		r.gh.compare[oldSHA[:7]+"...v1.1.0"] = ahead
		r.gh.mu.Unlock()
		if c, err := r.updater(oldSHA[:7]).Check(context.Background()); err != nil || (c != nil) != want {
			t.Errorf("a release %s of the build that runs: %+v, %v", ahead, c, err)
		}
	}
}
