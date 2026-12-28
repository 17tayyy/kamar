# Install kamar

On Linux or macOS, amd64 or arm64:

```sh
curl -fsSL https://raw.githubusercontent.com/17tayyy/kamar/main/install.sh | sh
```

It downloads kamar's latest release for your system, with the interface inside, checks its signature and its
checksum, installs it as `~/.local/bin/kamar` and says what it did. It installs nothing when either does not
match. `KAMAR_VERSION=vX.Y.Z` picks a release and `KAMAR_INSTALL_DIR` another folder; pass them to `sh`, as in
`curl … | KAMAR_VERSION=vX.Y.Z sh`. It checks the signature with `cosign` when you have it, and otherwise with
[cosign](https://github.com/sigstore/cosign)'s own release, whose checksum `install.sh` carries.

## Checking a release by hand

Each [release](https://github.com/17tayyy/kamar/releases) has a `kamar-<os>-<arch>` for each system,
`SHA256SUMS` with their checksums, and `SHA256SUMS.sigstore.json`, the signature of `SHA256SUMS`.
`.github/workflows/release.yml` builds them from the tag and signs with [Sigstore](https://www.sigstore.dev/)
without a key: Sigstore certifies which workflow, of which repository and at which tag, signed, and its public
log keeps the record, so there is no key that could leak, and nobody else, a fork included, can sign as this
repository. With [cosign](https://docs.sigstore.dev/cosign/system_config/installation/), in a folder with the
files of a release, with its tag in place of `vX.Y.Z`:

```sh
cosign verify-blob --bundle SHA256SUMS.sigstore.json \
  --certificate-identity https://github.com/17tayyy/kamar/.github/workflows/release.yml@refs/tags/vX.Y.Z \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS     # shasum -a 256 --ignore-missing -c SHA256SUMS on macOS
```

The first says `Verified OK` when this repository's release workflow signed `SHA256SUMS` for that tag; the
second, `kamar-<os>-<arch>: OK` for each file you downloaded. A pre-release made with the workflow's Run
workflow button, which runs only on `main`, is signed by the workflow there: `…/release.yml@refs/heads/main`
in place of `…@refs/tags/vX.Y.Z`. `install.sh` takes no other branch, since a `release.yml` changed on one
could sign any version. As such a signature does not say the version, the first line of `SHA256SUMS`, a
comment the checks skip, does: check that it is `# kamar vX.Y.Z`, the version you meant to download, as
`install.sh` does.

## From a clone

From a clone of this repository, `make build` makes kamar with its interface, and
`go build -o ~/.local/bin/kamar ./cmd/kamar` makes it without; `make release` makes what a release publishes,
in `build/release`.

## What the first commands do

`kamar demo` runs one task through the whole pipeline on an example repository it makes: a planner turns an
issue into a task, an agent works it in rounds judged by a gate, it tries its change end to end, a reviewer
reads it, and it ends in a draft pull request, written as a file. Every agent there is a scripted claude, so
you see what kamar does before it spends any of your Claude plan, and it needs neither Claude Code nor GitHub.

`kamar doctor` checks Claude Code and its sign-in, git and who commits, GitHub and its token, systemd (or
launchd on macOS), kamar's data folder, `kamar.yaml` and the port `kamar serve` listens on, and says how to
fix each thing that fails; and it says where `kamar worker` keeps its log.

`kamar init` reads a repository's `go.mod`, `package.json`, `pyproject.toml`, `Cargo.toml` or `Makefile`, at
its root and in the folders right under it, shows the entry it would add to `kamar.yaml`, with the setup and
the gates, and saves it once you say yes; `--agent` has a Claude Code agent read its CI and docs instead. Then
[`kamar run`](usage.md#run-one-task-now) or [`kamar serve`](usage.md#the-queue) take tasks on it. None of this
needs Linear, Tailscale or Cloudflare: they are for later, if you want them.
