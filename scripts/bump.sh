#!/usr/bin/env bash
# Compute the next release version from the latest vX.Y.Z git tag and print it.
#
#   scripts/bump.sh patch     0.2.0 -> 0.2.1   (bug fixes)
#   scripts/bump.sh minor     0.2.0 -> 0.3.0   (new functionality)
#   scripts/bump.sh major     0.2.0 -> 1.0.0   (breaking changes)
#   scripts/bump.sh 0.4.0     exact version (must be greater than the latest tag)
#
# The version lives in the git tag only (goreleaser ldflags, npm-publish.sh read
# it), so nothing is written: stdout is the bare new version, the "old -> new"
# line goes to stderr. Same semantics as kora's scripts/bump.sh.
set -euo pipefail
cd "$(dirname "$0")/.."

ARG="${1:-}"
if [[ -z "$ARG" || $# -gt 1 ]]; then
  cat >&2 <<USAGE
Usage: scripts/bump.sh <major|minor|patch|x.y.z>

  patch     auto-increment patch (bug fixes)
  minor     auto-increment minor (new functionality)
  major     auto-increment major (breaking changes)
  x.y.z     set exact version (must be greater than the latest tag)
USAGE
  exit 1
fi

# Latest strict vX.Y.Z tag, ordered numerically (BSD and GNU sort).
LATEST_TAG="$(git tag --list 'v*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' \
  | sort -t. -k1.2,1n -k2,2n -k3,3n | tail -n 1 || true)"
if [[ -z "$LATEST_TAG" ]]; then
  echo "bump: no vX.Y.Z tag found" >&2
  exit 1
fi
CURRENT="${LATEST_TAG#v}"
IFS='.' read -r MAJOR MINOR PATCH <<<"$CURRENT"

if [[ "$ARG" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  NEW="$ARG"
  IFS='.' read -r NMAJOR NMINOR NPATCH <<<"$NEW"
  # 10# forces base 10 (a component such as 08 is not octal).
  if (( 10#$NMAJOR < 10#$MAJOR )) \
    || (( 10#$NMAJOR == 10#$MAJOR && 10#$NMINOR < 10#$MINOR )) \
    || (( 10#$NMAJOR == 10#$MAJOR && 10#$NMINOR == 10#$MINOR && 10#$NPATCH <= 10#$PATCH )); then
    echo "bump: $NEW is not greater than the latest tag $LATEST_TAG" >&2
    exit 1
  fi
else
  case "$ARG" in
    major) MAJOR=$((10#$MAJOR + 1)); MINOR=0; PATCH=0 ;;
    minor) MINOR=$((10#$MINOR + 1)); PATCH=0 ;;
    patch) PATCH=$((10#$PATCH + 1)) ;;
    *)
      echo "bump: '$ARG' is not a version (x.y.z) nor major/minor/patch" >&2
      exit 1
      ;;
  esac
  NEW="${MAJOR}.${MINOR}.${PATCH}"
fi

if git rev-parse -q --verify "refs/tags/v${NEW}" >/dev/null; then
  echo "bump: tag v${NEW} already exists" >&2
  exit 1
fi

echo "${CURRENT} → ${NEW}" >&2
echo "${NEW}"
