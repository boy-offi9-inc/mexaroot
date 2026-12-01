#!/data/data/com.termux/files/usr/bin/sh
# One-line Termux install for mexaroot: downloads the latest release, verifies
# the checksum, and puts mexaroot + mexarootd on the PATH. No Go toolchain.
#
#   curl -fsSL https://raw.githubusercontent.com/boy-offi9-inc/mexaroot/main/scripts/install-termux.sh | sh
#
# Pin a version instead:
#   MEXAROOT_VERSION=v0.2.0 sh install-termux.sh
#
# The script fails safe: every download and check aborts the install before
# anything is written under $PREFIX/bin.

set -eu

REPO="boy-offi9-inc/mexaroot"
VERSION="${MEXAROOT_VERSION:-}"

msg() { printf '%s\n' "$*"; }
die() { printf 'install-termux: %s\n' "$*" >&2; exit 1; }

# --- Environment guards -----------------------------------------------------
if [ -z "${TERMUX_VERSION:-}" ] || [ ! -d "${PREFIX:-}" ]; then
	die "this script is for Termux (run it inside the Termux app)"
fi
ARCH="$(uname -m)"
case "$ARCH" in
	aarch64) ASSET_ARCH=arm64 ;;
	x86_64)  ASSET_ARCH=amd64 ;;
	*) die "unsupported architecture '$ARCH' (need aarch64 or x86_64)" ;;
esac

command -v curl >/dev/null 2>&1 || die "curl not found - run: pkg install curl"
command -v sha256sum >/dev/null 2>&1 || die "sha256sum not found - run: pkg install coreutils"

# --- Resolve the version ----------------------------------------------------
if [ -z "$VERSION" ]; then
	VERSION="$(curl -fsSL -o /dev/null -w '%{url_effective}' \
		"https://github.com/$REPO/releases/latest" | sed 's|.*/tag/||')" ||
		die "could not reach github.com to find the latest release"
	[ -n "$VERSION" ] || die "could not determine the latest release tag"
fi
case "$VERSION" in
	v*) ;;
	*) VERSION="v$VERSION" ;;
esac
msg "installing mexaroot $VERSION for linux/$ASSET_ARCH"

BASE="https://github.com/$REPO/releases/download/$VERSION"
ASSET="mexaroot_${VERSION#v}_linux_${ASSET_ARCH}.tar.gz"

# --- Download and verify ----------------------------------------------------
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

curl -fsSL --retry 3 -o "$TMP/$ASSET" "$BASE/$ASSET" ||
	die "download failed: $ASSET (does release $VERSION exist?)"
curl -fsSL --retry 3 -o "$TMP/checksums.txt" "$BASE/checksums.txt" ||
	die "download failed: checksums.txt"

cd "$TMP"
WANT="$(grep "  $ASSET\$" checksums.txt | awk '{print $1}')"
[ -n "$WANT" ] || die "$ASSET not listed in checksums.txt for release $VERSION"
GOT="$(sha256sum "$ASSET" | awk '{print $1}')"
[ "$GOT" = "$WANT" ] || die "checksum mismatch for $ASSET
  expected $WANT
  got      $GOT — do not install this archive"

# --- Install ----------------------------------------------------------------
tar -xzf "$ASSET"
for bin in mexaroot mexarootd; do
	[ -f "$bin" ] || die "archive $ASSET is missing $bin"
	install -m 0755 "$bin" "$PREFIX/bin/$bin"
done

msg "installed:"
msg "  $PREFIX/bin/mexaroot  ->  $($PREFIX/bin/mexaroot -version 2>/dev/null || echo 'unresponsive')"
msg "  $PREFIX/bin/mexarootd"
msg ""
msg "next: run 'mexarootd' to start the daemon, then 'mexaroot status'."
