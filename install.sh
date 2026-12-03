#!/bin/sh
# gmail-tui installer for macOS and Linux: downloads the release archive for
# this OS and CPU from GitHub, checks it against checksums.txt and installs the
# binary. No Go, Node or Homebrew needed.
#
#   curl -fsSL https://raw.githubusercontent.com/andsigno82/gmail-tui/main/install.sh | sh
#
# Environment:
#   GMAIL_TUI_VERSION      version to install, e.g. 0.2.0 (default: latest release)
#   GMAIL_TUI_INSTALL_DIR  target directory (default: $HOME/.local/bin)
#
# Windows: use Scoop or npm (see the README).
set -eu

REPO="andsigno82/gmail-tui"
BIN="gmail-tui"
DIR="${GMAIL_TUI_INSTALL_DIR:-$HOME/.local/bin}"

die() { echo "gmail-tui install: $*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || die "curl not found"
command -v tar >/dev/null 2>&1 || die "tar not found"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) die "unsupported OS $(uname -s): on Windows use Scoop or npm (https://github.com/$REPO#quickstart)" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) die "unsupported CPU $(uname -m): supported are amd64 and arm64" ;;
esac
# Rosetta: an x86_64 shell on Apple Silicon still gets the native binary.
if [ "$os" = darwin ] && [ "$arch" = amd64 ] \
  && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
  arch=arm64
fi

version="${GMAIL_TUI_VERSION:-}"
if [ -z "$version" ]; then
  # The /releases/latest redirect names the tag: no API call, no rate limit.
  url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")" \
    || die "cannot reach github.com"
  version="${url##*/}"
fi
version="${version#v}"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) die "cannot determine the version (got '$version')" ;;
esac

# Archive names of .goreleaser.yaml: <project>_<version>_<os>_<arch>.tar.gz
archive="${BIN}_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/v$version"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "downloading $BIN $version ($os/$arch)"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || die "download failed: $base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || die "download failed: $base/checksums.txt"

want="$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")"
[ -n "$want" ] || die "$archive is not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$archive" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  got="$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')"
else
  die "neither sha256sum nor shasum found: cannot verify the download"
fi
[ "$got" = "$want" ] || die "checksum mismatch for $archive"

tar -xzf "$tmp/$archive" -C "$tmp" "$BIN" || die "$BIN not found in $archive"
mkdir -p "$DIR"
# Copy then rename: replacing a running binary in place fails on some systems.
cp "$tmp/$BIN" "$DIR/.$BIN.new"
chmod 755 "$DIR/.$BIN.new"
mv -f "$DIR/.$BIN.new" "$DIR/$BIN"
echo "installed $DIR/$BIN"

case ":$PATH:" in
  *":$DIR:"*) echo "run: $BIN" ;;
  *) echo "$DIR is not in your PATH: add it (e.g. export PATH=\"$DIR:\$PATH\" in your shell profile), then run: $BIN" ;;
esac
