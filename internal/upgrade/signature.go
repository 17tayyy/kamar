package upgrade

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

// issuer is who tells Sigstore which workflow of GitHub Actions signs.
const issuer = "https://token.actions.githubusercontent.com"

// trust is whose certificates and logs a signature has to come from, and what it has to carry of them.
type trust struct {
	material root.TrustedMaterial
	options  []verify.VerifierOption
}

// sigstoreOptions are what cosign verify-blob asks of a signature: a certificate in the log of certificates, the
// signature in the transparency log, and a time, of that log or of a timestamp authority, within the certificate's.
var sigstoreOptions = []verify.VerifierOption{
	verify.WithSignedCertificateTimestamps(1),
	verify.WithTransparencyLog(1),
	verify.WithObserverTimestamps(1),
}

// sigstore is the trust in Sigstore's public instance, whose keys it brings up to date from Sigstore's own repository,
// starting at the root this kamar carries, and keeps in the data folder.
func (u *Updater) sigstore(ctx context.Context) (trust, error) {
	opts := tuf.DefaultOptions().WithContext(ctx).WithCachePath(filepath.Join(u.Data, "sigstore"))
	material, err := root.FetchTrustedRootWithOptions(opts)
	if err != nil {
		return trust{}, fmt.Errorf("bringing Sigstore's keys, to check the signature of a release: %w", err)
	}
	return trust{material: material, options: sigstoreOptions}, nil
}

// checkSignature says whether signature, a Sigstore bundle, is release.yml of repo's of sums, run for tag or, as
// workflow_dispatch runs it, on main: what install.sh checks with cosign. No other branch counts, as a release.yml
// changed there could sign any version.
func checkSignature(t trust, repo, tag string, sums, signature []byte) error {
	b := &bundle.Bundle{}
	if err := b.UnmarshalJSON(signature); err != nil {
		return fmt.Errorf("%w: its signature is not one kamar reads: %v", errBad, err)
	}
	signer := "^" + regexp.QuoteMeta("https://github.com/"+repo+"/.github/workflows/release.yml") +
		"@refs/(tags/" + regexp.QuoteMeta(tag) + "|heads/main)$"
	id, err := verify.NewShortCertificateIdentity(issuer, "", "", signer)
	if err != nil {
		return err
	}
	v, err := verify.NewVerifier(t.material, t.options...)
	if err != nil {
		return err
	}
	if _, err := v.Verify(b, verify.NewPolicy(verify.WithArtifact(bytes.NewReader(sums)), verify.WithCertificateIdentity(id))); err != nil {
		return fmt.Errorf("%w: the signature of its SHA256SUMS is not of release.yml of %s at %s: %v", errBad, repo, tag, err)
	}
	return nil
}
