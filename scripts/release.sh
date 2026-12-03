#!/usr/bin/env bash
# Guided release: checks, changelog entry, release commit and tag. Stops before
# any push or publish and prints the exact commands left to run.
#
#   scripts/release.sh <major|minor|patch|x.y.z> [--dry-run]
#   scripts/release.sh [--dry-run]    CHANGELOG.md already has a "## [X.Y.Z]" section
#                                     newer than the latest tag (prepared by hand)
#
# Steps (version rules: scripts/bump.sh):
#   1. refuse a dirty tree (CHANGELOG.md excepted) or a branch other than the default
#   2. version: from the argument via scripts/bump.sh, or from CHANGELOG.md
#   3. checks = what ci.yml runs: go vet, go test -race, CGO_ENABLED=0 go build,
#      golangci-lint and govulncheck (skipped with a warning when not installed)
#   4. scripts/npm-publish.sh --version X.Y.Z (assemble + npm pack --dry-run)
#   5. CHANGELOG.md entry, commit "chore: release X.Y.Z", tag vX.Y.Z (same tag
#      type as the latest tag: lightweight or annotated)
#   --dry-run runs 1-4 and prints what 5 would do, changing nothing.
#
# The CHANGELOG entry is the "## [Unreleased]" body when it has content; if it
# is empty, it is generated from the conventional commits since the previous
# tag (goreleaser's groups and exclusions in .goreleaser.yaml).
set -euo pipefail
cd "$(dirname "$0")/.."

DRY=0
ARG=""
for a in "$@"; do
  case "$a" in
    --dry-run) DRY=1 ;;
    -h|--help) sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    -*) echo "release: unknown option '$a'" >&2; exit 1 ;;
    *)
      [[ -z "$ARG" ]] || { echo "release: more than one version argument" >&2; exit 1; }
      ARG="$a" ;;
  esac
done

die() { echo "release: $*" >&2; exit 1; }
step() { echo; echo "== $* =="; }
warn() { echo "release: warning: $*" >&2; }

# ---- 1. guards -------------------------------------------------------------
step "1/5 working tree"
DEFAULT_BRANCH="$(git symbolic-ref -q --short refs/remotes/origin/HEAD 2>/dev/null | sed 's|^origin/||' || true)"
DEFAULT_BRANCH="${DEFAULT_BRANCH:-main}"
BRANCH="$(git rev-parse --abbrev-ref HEAD)"
[[ "$BRANCH" == "$DEFAULT_BRANCH" ]] \
  || die "on branch '$BRANCH', releases are cut from '$DEFAULT_BRANCH' (git switch $DEFAULT_BRANCH)"
DIRTY="$(git status --porcelain | grep -v -E '^.. CHANGELOG\.md$' || true)"
[[ -z "$DIRTY" ]] || die "working tree is not clean (only CHANGELOG.md may be modified):
$DIRTY"
if git rev-parse -q --verify "refs/remotes/origin/$DEFAULT_BRANCH" >/dev/null; then
  BEHIND="$(git rev-list --count "HEAD..origin/$DEFAULT_BRANCH")"
  [[ "$BEHIND" -eq 0 ]] || die "behind origin/$DEFAULT_BRANCH by $BEHIND commit(s): git pull --ff-only"
fi
echo "branch $BRANCH, tree clean"

# ---- 2. version ------------------------------------------------------------
step "2/5 version"
LATEST_TAG="$(git tag --list 'v*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' \
  | sort -t. -k1.2,1n -k2,2n -k3,3n | tail -n 1 || true)"
[[ -n "$LATEST_TAG" ]] || die "no vX.Y.Z tag found"
if [[ -n "$ARG" ]]; then
  VERSION="$(scripts/bump.sh "$ARG")"
else
  # Already prepared: the first "## [X.Y.Z]" heading of CHANGELOG.md, if newer than the tag.
  VERSION="$(sed -n 's/^## \[\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)\].*/\1/p' CHANGELOG.md | head -n 1)"
  [[ -n "$VERSION" && "$VERSION" != "${LATEST_TAG#v}" ]] \
    || die "no version given and CHANGELOG.md has no section newer than $LATEST_TAG: scripts/release.sh <major|minor|patch|x.y.z>"
  # bump.sh validates "greater than the latest tag" and "tag does not exist".
  scripts/bump.sh "$VERSION" >/dev/null
fi
TAG="v$VERSION"
PREV="$LATEST_TAG"
COMMITS="$(git rev-list --count --no-merges "$PREV..HEAD")"
[[ "$COMMITS" -gt 0 ]] || die "no commits since $PREV: nothing to release"
echo "$PREV → $TAG ($COMMITS commit(s))"

# ---- 3. checks -------------------------------------------------------------
step "3/5 checks (as ci.yml)"
echo "-- go vet ./..."
go vet ./...
echo "-- go test -race ./..."
go test -race ./...
echo "-- CGO_ENABLED=0 go build ./..."
CGO_ENABLED=0 go build ./...
if command -v golangci-lint >/dev/null; then
  echo "-- golangci-lint run ./..."
  golangci-lint run ./...
else
  warn "golangci-lint not installed, lint skipped (CI runs it: brew install golangci-lint)"
fi
if command -v govulncheck >/dev/null; then
  echo "-- govulncheck ./..."
  govulncheck ./...
else
  warn "govulncheck not installed, skipped (CI runs it: go install golang.org/x/vuln/cmd/govulncheck@latest)"
fi

# ---- 4. npm dry-run --------------------------------------------------------
step "4/5 npm package dry-run"
NPM_LOG="$(mktemp)"
trap 'rm -f "$NPM_LOG" "${BODY:-}" "${NEWCL:-}"' EXIT
scripts/npm-publish.sh --version "$VERSION" | tee "$NPM_LOG"
echo "-- summary"
for d in dist/npm/*/; do
  name="$(sed -n 's/^  "name": "\(.*\)",$/\1/p' "${d}package.json")"
  ver="$(sed -n 's/^  "version": "\(.*\)",$/\1/p' "${d}package.json")"
  echo "$name@$ver"
done
echo "(size and file count per package: see 'package size' / 'total files' above)"

# ---- 5. changelog, commit, tag ---------------------------------------------
step "5/5 changelog, commit, tag"
BODY="$(mktemp)"
# Entry body: hand-written [Unreleased] content wins, else generated from commits.
HAND="$(awk '/^## \[Unreleased\]/{f=1; next} /^## \[/{f=0} f && NF {print}' CHANGELOG.md)"
PREPARED=0
grep -q "^## \[$VERSION\]" CHANGELOG.md && PREPARED=1
if [[ "$PREPARED" -eq 1 ]]; then
  SOURCE="section already in CHANGELOG.md"
elif [[ -n "$HAND" ]]; then
  SOURCE="CHANGELOG.md [Unreleased] (hand-written)"
else
  SOURCE="conventional commits since $PREV"
  # Groups and exclusions of .goreleaser.yaml; headings in Keep a Changelog style.
  SUBJECTS="$(git log --no-merges --reverse --format=%s "$PREV..HEAD" \
    | grep -v -E '^(chore|ci|test|refactor|style)(\(.*\))?!?:' || true)"
  # "type(scope): text" -> "- scope: text"; "type: text" -> "- text"; anything else -> "- text"
  bullets() {
    sed -E -e 's/^[a-z]+\(([^)]*)\)!?: /- \1: /' -e 's/^[a-z]+!?: /- /' | sed -e '/^- /!s/^/- /'
  }
  section() { # <heading> <extended regex on the subject>
    local lines
    lines="$(grep -E "$2" <<<"$SUBJECTS" || true)"
    [[ -n "$lines" ]] || return 0
    printf '### %s\n\n' "$1"
    bullets <<<"$lines"
    echo
  }
  {
    section "Added" '^feat(\(.*\))?!?:'
    section "Fixed" '^fix(\(.*\))?!?:'
    section "Documentation" '^docs(\(.*\))?!?:'
  } >"$BODY"
  # "Changed" = every other non-excluded subject (goreleaser's "Others").
  OTHERS="$(grep -v -E '^(feat|fix|docs)(\(.*\))?!?:' <<<"$SUBJECTS" || true)"
  if [[ -n "$OTHERS" ]]; then
    {
      printf '### Changed\n\n'
      bullets <<<"$OTHERS"
      echo
    } >>"$BODY"
  fi
fi

DATE="$(date +%F)"
# Commit message: short summary of the same commits (cap 15 lines).
MSG_BODY="$(git log --no-merges --reverse --format='- %s' "$PREV..HEAD" \
  | grep -v -E '^- (chore|ci|test|refactor|style)(\(.*\))?!?:' || true)"
MSG_N="$(grep -c . <<<"$MSG_BODY" || true)"
if [[ "$MSG_N" -gt 15 ]]; then
  MSG_BODY="$(head -n 15 <<<"$MSG_BODY")
- … and $((MSG_N - 15)) more"
fi
COMMIT_MSG="chore: release $VERSION"
[[ -z "$MSG_BODY" ]] || COMMIT_MSG="$COMMIT_MSG

Changes since $PREV:
$MSG_BODY"

TAG_KIND="$(git cat-file -t "$PREV")"   # tag = annotated, commit = lightweight
if [[ "$TAG_KIND" == "tag" ]]; then TAG_DESC="annotated"; else TAG_DESC="lightweight"; fi

if [[ "$DRY" -eq 1 ]]; then
  echo "[dry-run] nothing changed. A real run would:"
  if [[ "$PREPARED" -eq 1 ]]; then
    echo "  - keep the CHANGELOG.md section ## [$VERSION] as it is (source: $SOURCE)"
  else
    echo "  - add to CHANGELOG.md:  ## [$VERSION] - $DATE   (source: $SOURCE)"
    sed 's/^/      /' "$BODY"
  fi
  echo "  - update the [Unreleased] and [$VERSION] compare links of CHANGELOG.md"
  echo "  - commit:"
  sed 's/^/      /' <<<"$COMMIT_MSG"
  echo "  - create $TAG_DESC tag $TAG"
  echo
  echo "Then you would run: git push origin $DEFAULT_BRANCH $TAG"
  exit 0
fi

NEWCL="$(mktemp)"
BASE_URL="$(sed -n 's|^\[Unreleased\]: \(.*\)/compare/.*|\1|p' CHANGELOG.md)"
HAVE_LINK=0
grep -q "^\[$VERSION\]: " CHANGELOG.md && HAVE_LINK=1
awk -v ver="$VERSION" -v date="$DATE" -v prev="$PREV" -v tag="$TAG" \
    -v base="$BASE_URL" -v bodyfile="$BODY" -v hand="$([[ -n "$HAND" ]] && echo 1 || echo 0)" \
    -v prepared="$PREPARED" -v havelink="$HAVE_LINK" '
  /^## \[Unreleased\]/ && !done && prepared == "1" { print; done = 1; next }
  /^## \[Unreleased\]/ && !done {
    print; print ""; print "## [" ver "] - " date; done = 1
    if (hand == "0") { print ""; while ((getline l < bodyfile) > 0) print l; skipblank = 1 }
    next
  }
  skipblank && /^$/ { skipblank = 0; next }
  /^\[Unreleased\]: / && base != "" {
    print "[Unreleased]: " base "/compare/" tag "...HEAD"
    if (havelink == "0") print "[" ver "]: " base "/compare/" prev "..." tag
    next
  }
  { print }
' CHANGELOG.md >"$NEWCL"
cat "$NEWCL" >CHANGELOG.md
echo "CHANGELOG.md: ## [$VERSION] - $DATE ($SOURCE)"

git add CHANGELOG.md
# --allow-empty: a section prepared and already committed leaves nothing to stage.
git commit -q --allow-empty -m "$COMMIT_MSG" -- CHANGELOG.md
if [[ "$TAG_KIND" == "tag" ]]; then
  git tag -a "$TAG" -m "$TAG"
else
  git tag "$TAG"
fi
echo "commit $(git rev-parse --short HEAD) and $TAG_DESC tag $TAG created (nothing pushed)"

cat <<DONE

Review the CHANGELOG entry (git show HEAD). To change it:
  edit CHANGELOG.md && git commit --amend --no-edit CHANGELOG.md && git tag -f $TAG

Left to run by hand (the push of the tag starts everything else):
  git push origin $DEFAULT_BRANCH $TAG

On tag push, .github/workflows/release.yml runs:
  - goreleaser: GitHub release with archives and checksums, Homebrew cask in
    andsigno82/homebrew-gmail-tui and Scoop manifest in andsigno82/scoop-gmail-tui
    (secret TAP_GITHUB_TOKEN); install.sh picks up the new release by itself
  - npm: ./scripts/npm-publish.sh --publish (gmail-tui + 5 platform packages, OIDC
    trusted publishing). No manual npm publish needed.
Check: gh run watch   |   gh release view $TAG   |   npm view gmail-tui version
DONE
