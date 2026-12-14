#!/bin/sh
# install.sh installs kamar from a release of github.com/17tayyy/kamar:
#
#   curl -fsSL https://raw.githubusercontent.com/17tayyy/kamar/main/install.sh | sh
#
# It picks the build for this system, downloads it with the release's SHA256SUMS and SHA256SUMS.sigstore.json, checks
# with cosign that release.yml of that repository signed SHA256SUMS, then that the build is the one SHA256SUMS names,
# and only then installs it. It refuses, installing nothing, when either does not match. Without cosign on the PATH it
# uses cosign's release for this system, which it downloads and checks against the checksum written below first.
#
# KAMAR_VERSION      the release to install, such as v0.1.0; the latest by default
# KAMAR_INSTALL_DIR  the folder kamar goes in; ~/.local/bin by default
# KAMAR_REPO         the repository whose releases to install, such as a fork; 17tayyy/kamar by default
# KAMAR_COSIGN       the cosign to check the signature with; cosign on the PATH by default
# KAMAR_GITHUB       the address that stands for https://github.com, as tests do
set -eu

repo=${KAMAR_REPO:-17tayyy/kamar}
github=${KAMAR_GITHUB:-https://github.com}
dir=${KAMAR_INSTALL_DIR:-$HOME/.local/bin}
version=${KAMAR_VERSION:-}
issuer=https://token.actions.githubusercontent.com
# Downloads take https only, but for a KAMAR_GITHUB at http, as in tests: curl with --proto, and wget, which has no
# option that every wget knows for it, by refusing a redirect to http in the headers it shows.
proto='=https'
https_only=1
case $github in http://*) proto='=https,http' https_only= ;; esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM

# cosign's release that install.sh uses when there is none on the PATH, and its checksum for each system.
cosign_version=v3.1.6
cosign_sha256() {
	case $1 in
	linux-amd64) echo 318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6 ;;
	linux-arm64) echo bbb2ebc765f483cf9fac42da8763dddc2b55b350ee12ea0c44a520a6d6d52334 ;;
	darwin-amd64) echo a91eebd5824c1d40a2f3fb730a65f470ec0acf99e5c63dc7b79c322eeb9b5549 ;;
	darwin-arm64) echo 0ce6045c42e9f21427b3a8b70d54b130ca35cdd88a38358cc303fc6fec7366ba ;;
	esac
}

say() { printf 'kamar install: %s\n' "$*" >&2; }
fail() {
	say "$*"
	say "nothing was installed"
	exit 1
}

# get downloads $1 to $2 with wget, keeping in $tmp/wget.log the addresses it was sent to, which wget -S shows as
# "Location: <url>", with " [following]" after it in GNU's wget; it fails on a redirect to http.
get() {
	wget -S -O "$2" "$1" 2>"$tmp/wget.log" || return 1
	tr -d '\r' <"$tmp/wget.log" | sed -n 's/^ *[Ll]ocation: *\([^ ]*\).*/\1/p' >"$tmp/wget.to"
	if [ -n "$https_only" ] && grep -qi '^http:' "$tmp/wget.to"; then
		say "$1 sent the download to $(grep -i '^http:' "$tmp/wget.to" | head -n 1), which is not https"
		return 1
	fi
}

# fetch downloads $1 to $2.
fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --proto "$proto" -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		get "$1" "$2"
	else
		fail "neither curl nor wget is installed"
	fi
}

# latest prints the tag of the repository's latest release, which GitHub's /releases/latest redirects to.
latest() {
	if command -v curl >/dev/null 2>&1; then
		url=$(curl -fsSL --proto "$proto" -o /dev/null -w '%{url_effective}' "$github/$repo/releases/latest")
	elif command -v wget >/dev/null 2>&1; then
		get "$github/$repo/releases/latest" /dev/null || return 1
		url=$(tail -n 1 "$tmp/wget.to")
	else
		fail "neither curl nor wget is installed"
	fi
	case $url in
	*/releases/tag/*) echo "${url##*/releases/tag/}" ;;
	*) return 1 ;;
	esac
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		fail "neither sha256sum nor shasum is installed"
	fi
}

case $(uname -s) in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "kamar has no release for $(uname -s); it has for Linux and macOS" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "kamar has no release for $(uname -m); it has for amd64 and arm64" ;;
esac
platform=$os-$arch
file=kamar-$platform

if [ -z "$version" ]; then
	version=$(latest) || fail "could not find the latest release of $repo at $github/$repo/releases/latest"
fi
case $version in
v*) ;;
*) fail "the release must be a tag starting with v, such as v0.1.0, not $version" ;;
esac
if printf '%s' "$version" | grep -q '[^A-Za-z0-9._+-]'; then
	fail "the release $version has characters a release tag does not take"
fi

base=$github/$repo/releases/download/$version
say "downloading $file of $repo $version"
for f in "$file" SHA256SUMS SHA256SUMS.sigstore.json; do
	fetch "$base/$f" "$tmp/$f" || fail "could not download $base/$f"
done

cosign=${KAMAR_COSIGN:-}
if [ -z "$cosign" ]; then
	if command -v cosign >/dev/null 2>&1; then
		cosign=cosign
	else
		say "cosign is not installed: using cosign $cosign_version for this run"
		fetch "https://github.com/sigstore/cosign/releases/download/$cosign_version/cosign-$platform" "$tmp/cosign" ||
			fail "could not download cosign $cosign_version"
		[ "$(sha256 "$tmp/cosign")" = "$(cosign_sha256 "$platform")" ] ||
			fail "cosign $cosign_version for $platform does not match the checksum install.sh has for it"
		chmod +x "$tmp/cosign"
		cosign=$tmp/cosign
	fi
fi

# SHA256SUMS has to be signed by release.yml of the repository, run for this tag or, as workflow_dispatch runs it, on
# main. Only main: a release.yml changed on another branch could sign any version.
quoted=$(printf '%s' "$version" | sed 's/[.+]/\\&/g')
workflow=$(printf '%s' "https://github.com/$repo/.github/workflows/release.yml" | sed 's/[.+]/\\&/g')
identity="^$workflow@refs/(tags/$quoted|heads/main)\$"
say "checking the signature of SHA256SUMS: signed by release.yml of $repo, at $version or on main"
if ! "$cosign" verify-blob --bundle "$tmp/SHA256SUMS.sigstore.json" \
	--certificate-identity-regexp "$identity" --certificate-oidc-issuer "$issuer" \
	"$tmp/SHA256SUMS" >"$tmp/cosign.log" 2>&1; then
	sed 's/^/  /' "$tmp/cosign.log" >&2
	fail "the signature of SHA256SUMS does not match: this is not what $repo published as $version"
fi

# The signature does not say the version when release.yml ran on main, and that of a tag does not stop a release from
# carrying another tag's files: SHA256SUMS names its version in its first line, and it has to be the one asked for.
[ "$(sed -n 1p "$tmp/SHA256SUMS" | tr -d '\r')" = "# kamar $version" ] ||
	fail "SHA256SUMS was signed for another version: its first line is not \"# kamar $version\""

want=$(awk -v f="$file" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || fail "SHA256SUMS of $version does not name $file"
got=$(sha256 "$tmp/$file")
say "checking the checksum of $file: $got"
[ "$got" = "$want" ] || fail "the checksum of $file does not match SHA256SUMS, which says $want"

mkdir -p "$dir" || fail "could not create $dir"
chmod 755 "$tmp/$file"
# A copy in the same folder, renamed over kamar, replaces it at once, also while it runs.
cp "$tmp/$file" "$dir/.kamar.new" || fail "could not write in $dir"
mv -f "$dir/.kamar.new" "$dir/kamar" || fail "could not install $dir/kamar"

say "installed $repo $version for $platform as $dir/kamar, its signature and checksum checked"
"$dir/kamar" version >&2 || true
case :${PATH:-}: in
*:"$dir":*) ;;
*) say "$dir is not on your PATH: add it, as with export PATH=\"$dir:\$PATH\" in your shell's profile" ;;
esac
