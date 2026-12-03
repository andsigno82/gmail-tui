#!/usr/bin/env bash
# Assemble and publish the gmail-tui npm distribution (turbo/esbuild
# platform-package model — the pattern used by esbuild, biome, turborepo;
# adapted from kora's scripts/npm-publish.sh):
#   gmail-tui                  shim bin/gmail-tui.js + optionalDependencies
#   gmail-tui-<platform>       one Go binary per package, os/cpu constrained
#
#   ./scripts/npm-publish.sh             assemble into dist/npm + npm pack --dry-run
#   ./scripts/npm-publish.sh --publish   also publish (requires npm auth;
#                                        platform packages first; a package
#                                        whose version is already on npm is
#                                        skipped, so a failed job can be re-run)
#   ./scripts/npm-publish.sh --version X.Y.Z   use X.Y.Z instead of the git tag
#                                        (scripts/release.sh uses it before the
#                                        tag exists)
#
# By default the version comes from `git describe --tags` (strip the leading v);
# in CI the release workflow runs on the tag, so it matches the goreleaser version.
set -euo pipefail
cd "$(dirname "$0")/.."

PUBLISH=0
VERSION=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --publish) PUBLISH=1; shift ;;
    --version)
      [[ -n "${2:-}" ]] || { echo "npm-publish: --version needs X.Y.Z" >&2; exit 1; }
      VERSION="$2"; shift 2 ;;
    *) echo "npm-publish: unknown argument '$1'" >&2; exit 1 ;;
  esac
done

if [[ -z "$VERSION" ]]; then
  VERSION="$(git describe --tags --exact-match 2>/dev/null || git describe --tags 2>/dev/null || echo '')"
fi
VERSION="${VERSION#v}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  echo "npm-publish: need an exact vX.Y.Z tag (got: '${VERSION:-none}')" >&2; exit 1; }
command -v npm >/dev/null || { echo "npm-publish: npm not found" >&2; exit 1; }

# platform key (npm package suffix) | os | cpu | goos/goarch
PLATFORMS=(
  "darwin-arm64|darwin|arm64|darwin/arm64"
  "darwin-x64|darwin|x64|darwin/amd64"
  "linux-x64|linux|x64|linux/amd64"
  "linux-arm64|linux|arm64|linux/arm64"
  "windows-x64|win32|x64|windows/amd64"
)

OUT="dist/npm"
rm -rf "$OUT"

# ---- main package: gmail-tui ---------------------------------------------
maindir="$OUT/gmail-tui"
mkdir -p "$maindir/bin"
cp packaging/npm/bin/gmail-tui.js "$maindir/bin/gmail-tui.js"
chmod +x "$maindir/bin/gmail-tui.js"
cp README.md LICENSE "$maindir/" 2>/dev/null || cp README.md "$maindir/"
cat > "$maindir/package.json" <<EOF
{
  "name": "gmail-tui",
  "version": "${VERSION}",
  "description": "A Gmail client for your terminal, built with Charm.",
  "license": "MIT",
  "bin": { "gmail-tui": "bin/gmail-tui.js" },
  "files": ["bin/", "LICENSE", "README.md"],
  "repository": { "type": "git", "url": "https://github.com/andsigno82/gmail-tui" },
  "optionalDependencies": {
$(for p in "${PLATFORMS[@]}"; do printf '    "gmail-tui-%s": "%s"' "$(cut -d'|' -f1 <<<"$p")" "$VERSION"; echo -n ","; done | sed 's/,$//')
  },
  "engines": { "node": ">=16" },
  "private": false
}
EOF

# ---- platform packages: binary only ---------------------------------------
for p in "${PLATFORMS[@]}"; do
  key="$(cut -d'|' -f1 <<<"$p")"
  os="$(cut -d'|' -f2 <<<"$p")"
  cpu="$(cut -d'|' -f3 <<<"$p")"
  goos="$(cut -d'|' -f4 <<<"$p" | cut -d/ -f1)"
  goarch="$(cut -d'|' -f4 <<<"$p" | cut -d/ -f2)"
  pdir="$OUT/gmail-tui-$key"
  mkdir -p "$pdir/bin"
  bin_name=gmail-tui
  [[ "$goos" == windows ]] && bin_name=gmail-tui.exe
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
    -ldflags "-X main.version=${VERSION}" -o "$pdir/bin/$bin_name" ./cmd/gmail-tui
  cat > "$pdir/package.json" <<EOF
{
  "name": "gmail-tui-${key}",
  "version": "${VERSION}",
  "description": "gmail-tui binary for ${key}",
  "license": "MIT",
  "os": ["${os}"],
  "cpu": ["${cpu}"],
  "files": ["bin/"],
  "repository": { "type": "git", "url": "https://github.com/andsigno82/gmail-tui" },
  "private": false
}
EOF
done

echo "== dist/npm assembled =="
find "$OUT" -maxdepth 1 -type d | sort
echo "== npm pack --dry-run (content check) =="
for d in "$OUT"/gmail-tui-* "$OUT"/gmail-tui; do
  echo "--- $(basename "$d") ---"
  (cd "$d" && npm pack --dry-run 2>&1 | grep -E "package size|total files" | head -2)
done

if [[ "$PUBLISH" -eq 1 ]]; then
  echo "== publish =="
  for d in "$OUT"/gmail-tui-* "$OUT"/gmail-tui; do
    name="$(basename "$d")"
    # Idempotent: npm refuses to republish a version (EPUBLISHCONFLICT).
    if npm view "${name}@${VERSION}" version >/dev/null 2>&1; then
      echo "${name}@${VERSION} already on npm, skipped"
      continue
    fi
    (cd "$d" && npm publish --access public)
  done
  echo "published gmail-tui ${VERSION} (+${#PLATFORMS[@]} platform packages)"
fi
