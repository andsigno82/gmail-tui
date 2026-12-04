# Releasing gmail-tui

How a maintainer cuts a release. One command prepares it locally, one push
publishes it everywhere: GitHub Releases, Homebrew, Scoop, npm and the
`install.sh` script. Nothing is uploaded by hand.

The version lives only in the git tag `vX.Y.Z` (Semantic Versioning). GoReleaser
reads it for the binaries, `scripts/npm-publish.sh` for the npm packages.

## Quick checklist

1. Work on `main` with [Conventional Commits](https://www.conventionalcommits.org)
   (`feat:`, `fix:`, `docs:` …). Optionally write the release notes by hand under
   `## [Unreleased]` in `CHANGELOG.md`; if that section is empty, the notes are
   generated from the commits.
2. From a clean `main`, up to date with `origin/main`:
   ```sh
   scripts/release.sh patch      # bug fixes            0.3.0 -> 0.3.1
   scripts/release.sh minor      # new functionality    0.3.0 -> 0.4.0
   scripts/release.sh major      # breaking changes     0.3.0 -> 1.0.0
   ```
   Add `--dry-run` to see what it would do without changing anything.
3. Review the result, then push the branch and the tag:
   ```sh
   git show HEAD                       # the CHANGELOG entry
   git push origin main vX.Y.Z
   ```
4. Follow the release workflow and check the result:
   ```sh
   gh run watch
   gh release view vX.Y.Z
   npm view gmail-tui version          # the registry can lag a minute behind the job
   ```

## What `scripts/release.sh` does

1. Refuses a dirty tree (only `CHANGELOG.md` may be modified), a branch other
   than `main`, or a `main` behind `origin/main`.
2. Computes the version with `scripts/bump.sh` (never backwards, never an
   existing tag). `scripts/bump.sh <major|minor|patch|x.y.z>` alone prints the
   next version and changes nothing.
3. Runs what CI runs: `go vet`, `go test -race`, `CGO_ENABLED=0 go build`, plus
   `golangci-lint` and `govulncheck` when installed (a warning otherwise):
   ```sh
   brew install golangci-lint
   go install golang.org/x/vuln/cmd/govulncheck@latest
   ```
4. Assembles the npm packages and runs `npm pack --dry-run`
   (`scripts/npm-publish.sh --version X.Y.Z`).
5. Adds the `## [X.Y.Z]` section to `CHANGELOG.md` (the `[Unreleased]` body if it
   has content, otherwise generated from the conventional commits since the
   previous tag, with the GoReleaser exclusions) and updates the compare links.
6. Commits `chore: release X.Y.Z` and creates the tag `vX.Y.Z` (lightweight or
   annotated, like the latest tag).

It never pushes. With no argument it uses a `## [X.Y.Z]` section you already
wrote in `CHANGELOG.md`. To change the entry after the run:

```sh
# edit CHANGELOG.md, then
git commit --amend --no-edit CHANGELOG.md && git tag -f vX.Y.Z
```

## What the tag push publishes

`.github/workflows/release.yml` runs two jobs:

| Job | Publishes | Credentials |
|---|---|---|
| `release` (GoReleaser, `.goreleaser.yaml`) | GitHub release with archives for macOS, Linux (amd64, arm64) and Windows (amd64) and `checksums.txt`; Homebrew cask in `andsigno82/homebrew-gmail-tui`; Scoop manifest in `andsigno82/scoop-gmail-tui` | `GITHUB_TOKEN`, `TAP_GITHUB_TOKEN` |
| `npm` (`scripts/npm-publish.sh --publish`) | `gmail-tui` and the five `gmail-tui-<platform>` packages, with provenance | npm trusted publishing (OIDC), no token |

`install.sh` needs no step: it always downloads the latest release.

What users run:

```sh
brew install andsigno82/gmail-tui/gmail-tui
curl -fsSL https://raw.githubusercontent.com/andsigno82/gmail-tui/main/install.sh | sh
npm install -g gmail-tui                 # or: npx gmail-tui
scoop bucket add gmail-tui https://github.com/andsigno82/scoop-gmail-tui
scoop install gmail-tui/gmail-tui
```

## One-time setup (already done for this repo)

Needed again only when a credential expires or the setup is moved to a fork.

- **`TAP_GITHUB_TOKEN`** (repository secret): a fine-grained personal access token
  with **Contents: read and write** on `homebrew-gmail-tui` and `scoop-gmail-tui`.
  `GITHUB_TOKEN` cannot push to other repositories. The token has an expiry date:
  renew it before then, then `gh secret set TAP_GITHUB_TOKEN -R andsigno82/gmail-tui`.
  Editing the repositories of an existing token keeps its value.
- **npm trusted publisher** on each of the six packages: user `andsigno82`,
  repository `gmail-tui`, workflow `release.yml`, no environment, with
  **`npm publish` allowed**. From a terminal logged in to npm (`npm login`):
  ```sh
  for p in gmail-tui gmail-tui-darwin-arm64 gmail-tui-darwin-x64 \
           gmail-tui-linux-x64 gmail-tui-linux-arm64 gmail-tui-windows-x64; do
    npm trust github "$p" --repo andsigno82/gmail-tui --file release.yml --allow-publish
  done
  npm trust list gmail-tui                # check one
  ```
  A trusted publisher cannot be edited: revoke it (`npm trust revoke <pkg> --id=<id>`)
  and create it again.

## Troubleshooting

- **The `npm` job failed halfway.** Re-run only that job:
  `gh run rerun <run-id> --failed`. Versions already on npm are skipped.
- **`npm error code E404` on `PUT https://registry.npmjs.org/gmail-tui-…`.** The
  OIDC exchange was refused and npm fell back to the placeholder token of
  `actions/setup-node`. Check the package's trusted publisher (`npm trust list <pkg>`
  or the package settings on npmjs.com): every field must match
  exactly, `npm publish` must be allowed (new configurations allow only
  `npm stage publish` by default), and a new configuration must publish within
  two days or it expires. Fix it, then re-run the job.
- **The `release` job failed on the Homebrew or Scoop step.** Usually
  `TAP_GITHUB_TOKEN` expired or lacks one of the two repositories. The GitHub
  release may already be published while the `npm` job (it needs `release`) did
  not run: fix the token, then `gh run rerun <run-id> --failed`.
- **`release.sh` refuses to run.** Commit or stash your changes, switch to `main`
  and `git pull --ff-only`.
