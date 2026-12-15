# AGENTS.md

Guidance for AI coding agents working on **gmail-tui**: a Gmail client for the
terminal, written in Go with the Charm v2 stack (bubbletea/bubbles/lipgloss),
talking IMAP/SMTP with an App Password (no OAuth, no Google Cloud project).

Human-facing docs: [README.md](README.md) (usage, keymap, CLI),
[CONTRIBUTING.md](CONTRIBUTING.md) (dev setup, rules), [RELEASING.md](RELEASING.md)
(release procedure), [ROADMAP.md](ROADMAP.md), [SECURITY.md](SECURITY.md). Design spec and implementation plans:
`docs/superpowers/specs/` and `docs/superpowers/plans/`.

## Commands

Setup, quality gates, commit style and PR rules: see
[CONTRIBUTING.md](CONTRIBUTING.md). CI also runs `govulncheck ./...`, which
must stay clean. Run without credentials: `go run ./cmd/gmail-tui` → wizard →
`s` = demo mode.

Toolchain: `go 1.26.0` floor (required by `charm.land/*/v2`), `toolchain go1.27.5`
(pinned for a govulncheck-clean stdlib). CI uses Go 1.27.5.

## Layout

```
cmd/gmail-tui/        main: subcommand dispatch, wiring (config, keyring, store, TUI)
internal/app/         root bubbletea Model: view routing, status bar, keys, ops, search, watch, compose, wizard, demo
internal/ui/          view components: inbox, thread (+ ":" cmdmode), composer, wizard, styles
internal/ui/render/   block renderers (buttons, tables, quotes, lists, links, attachment chips) → lines + render.Zone (Piano 15)
internal/ui/overlay/  floating windows with shadow; internal/ui/statusline/ segmented status bar; internal/ui/foldertree/ folder tree and unread counts
internal/mail/        MailStore interface (store.go) + in-memory Mock (mock.go)
internal/mcpserver/   MCP server over stdio (`gmail-tui mcp`), mailbox-read-only Reader, confined attachment downloads, untrusted-content markers; never imports go-imap
internal/mail/imap/   the ONLY IMAP implementation (go-imap v2), IDLE watch, idleGate; ctx-aware dial (dial.go), trace steps (steps.go)
internal/mail/smtp/   MIME builder (text parts with Content-Transfer-Encoding) + STARTTLS sender (go-smtp)
internal/mail/cache/  bbolt cache: message bodies (LRU, 200), folder and thread snapshots, invalidated by uidvalidity
internal/msg/         normalized types, MIME parsing (enmime), Gmail-style query parser, richtext (body → blocks, Piano 15)
internal/cmd/         CLI subcommands: doctor, fetch, login, send
internal/config/      TOML config at ~/.config/gmail-tui/config.toml
internal/keyring/     keychain via system CLIs (security / secret-tool), env → keychain resolution
internal/theme/       embedded TOML themes → 14 semantic slots
internal/trace/       optional timing trace (GMAIL_TUI_TRACE=1): core + tracestore/tracetea wrappers; privacy: only names, durations, counts, bytes
site/                 GitHub Pages landing page (self-contained index.html)
docs/                 demo.tape (VHS) → demo.gif, smoke-checklist.md, specs/plans
```

## Architecture rules (non-negotiable)

1. **`mail.MailStore` is the backend contract** (`internal/mail/store.go`).
   `internal/app` and `internal/ui` talk only to the interface, never to IMAP.
   IMAP code lives in `internal/mail/imap` and nowhere else. Check:
   ```sh
   grep -rn "go-imap" internal --include="*.go" -l | grep -v internal/mail/imap   # must print nothing
   ```
   Eccezione dichiarata (Piano 8, D8-1): `third_party/go-imap/` è la copia in-tree
   patchata di go-imap, agganciata con `replace` in `go.mod`. È fuori da `internal/`,
   quindi la grep non la vede; è esclusa dal lint (`.golangci.yml`). Resta identica a
   upstream salvo i file elencati in `third_party/go-imap/PATCHES.md`.
2. **MailStore ops are serialized** (one at a time, single IMAP connection).
   The IMAP backend queues ops through its `idleGate` (interrupts IDLE safely).
   Read the contract comments in `store.go` before changing `Watch`, `Archive`,
   `ApplyLabel`, `Trash`, `ListMailboxes` or search semantics (e.g. `HasAttachment` is a client-side
   post-filter, `ThreadLen` is always 1).
3. **UI uses theme slots only, never hard-coded colors.** Styles derive from
   themes in `internal/ui/styles`. If no slot fits, raise it instead of adding a color.
   Exception (Piano 7.2, U1): the text color on colored bars is computed by `onColor`
   (`internal/ui/styles/styles.go`): the first of the theme's `fg`/`bg` that reaches
   WCAG 4.5:1 against the bar, otherwise black or white. Those two literals are the
   only ones allowed in that package. `TestContrastoStiliConSfondo` (`styles_test.go`)
   requires every style with a background to reach 4.5:1 on every theme, dark and light.
   Derivations in use (Piano 15, the only ones): `mescola` (linear sRGB mix of two slots,
   e.g. chip tints at `frazioneTinta` 0.50), `lipgloss.Blend1D` (quote bar levels, window
   and splash titles, window borders via `BorderForegroundBlend`), and the shadow `░` in the
   `border` slot. Gradients go on separators, borders and titles only, never on body text.
4. **No CGO.** Every target builds with `CGO_ENABLED=0`. This is why the keyring
   shells out to `security`/`secret-tool` instead of using go-keyring.
5. **Gmail hosts are fixed** (`imap.gmail.com:993`, `smtp.gmail.com:587`
   STARTTLS, constants in `cmd/gmail-tui/main.go`); not configurable in v1.
6. Password resolution order everywhere: `GMAIL_APP_PASSWORD` env → system
   keychain → absent (demo mode). Secrets must stay masked in errors and logs.
7. **Connect before any read.** Startup is `beginSession` → `connectCmd`
   (90 s timeout) → `connResult`: on success list load + `Watch`, on failure an
   error status and `R` to retry. A retry never runs concurrent `Connect`s
   (`connectFailed` is cleared at dispatch). `Store.Connect` honours its ctx for
   the whole dial and login: it closes the connection when the ctx expires
   (`dialSession`, `internal/mail/imap/dial.go`). A ctx without a deadline gets
   `connectBudget` (90 s), so the reconnects of `Watch` and `UnreadCounts` and
   `gmail-tui fetch` cannot hang on a login the server never answers.
8. **Bcc never appears in headers** (`internal/mail/smtp/mime.go`): it is an
   RCPT-only recipient.
9. **The MCP server stays plain text and never becomes a GitHub client.**
   `internal/mcpserver` never imports `internal/msg/richtext` or `internal/ui/*`
   (`TestIsolamentoRenderer`), and `Reader` has no `UnreadCounts`
   (`TestReaderSenzaUnreadCounts`). `FetchAttachment` is the mailbox read used by
   `download_attachment`; `SaveAttachment` and every mailbox write stay out of `Reader`.
   GitHub issue creation is external to the server: no `os/exec`, direct HTTP or GitHub
   client in this package (`TestPackageNoGitHubClientOrProcessExecutor`).

## Testing conventions

- **TDD**: write the failing test first. Every package has tests to imitate.
- No network, no Docker in tests: IMAP tests run against an in-process
  `imapmemserver`, SMTP tests against an in-process go-smtp server (self-signed TLS).
- UI/app tests drive the model with `*mail.Mock` (`internal/mail/mock.go`);
  `Mock.Emit` simulates push events. Wrap the Mock when you need real-store
  behavior the Mock hides (see `internal/app/connect_test.go`: the no-op
  `Mock.Connect` once masked a real "store not connected" bug).
- Time-dependent UI (relative dates, double-click) uses injectable clocks
  (`clock func() time.Time`); never call `time.Now` directly in testable paths.
- **TLS dial**: `Options.TLSConfig` (test-only) carries the CA of a self-signed
  certificate, as `dial_test.go` does; the SMTP STARTTLS test skips verification
  instead (`InsecureSkipVerify`, in test code only). Never add `InsecureSkipVerify`
  to production code.
- Adding a theme needs no test changes: `TestEveryEmbeddedThemeValid` validates
  every file in `internal/theme/themes/`.

## Code style

- Follow the existing code exactly. Package docs and code comments are in
  **Italian**; user-visible TUI/CLI strings are Italian too (e.g.
  `"connessione fallita: … — premi R per riprovare"`). Public docs (README,
  CONTRIBUTING, CHANGELOG, site) are in **English**.
- Comments often reference the spec/plan task that motivated the code
  (e.g. `Piano 4, Task 5`); keep that convention for non-obvious decisions.
- Charm v2 APIs: `View() tea.View`, imports from `charm.land/...`; v2 removed
  `AdaptiveColor` (use the `compat` package as `internal/ui/styles` does) and
  bubbles/list has no mouse handling (custom handler in `internal/ui/inbox`).
- MIME parsing keeps `DisableTextConversion`: `text/plain` wins, HTML → text
  via k3a/html2text only as fallback.
- `fmt.Fprint*` is excluded from errcheck (CLI diagnostic output); every other
  error must be handled.
- The composer (`internal/ui/composer`) is adapted from charmbracelet/pop (MIT):
  keep the attribution in the code and in the README.

## Gotchas

- **Value receivers on bubbletea models**: `Model` methods use value receivers,
  so state mutated in a helper is lost unless the model is returned. Command
  builders such as `beginSession` stay pure; state changes happen at the call
  sites in `Update`. staticcheck SA4005 has already caught a real bug here.
- **Reserved keys**: `f` = forward, `b` is free, `,` = settings menu (inbox and thread), `Tab` = list/preview focus (two-column layout only). The thread viewport keymap is
  rebound (`internal/ui/thread/thread.go`) so `f`/`b` no longer page; paging
  is `pgup`/`pgdn`/`space` and `d`/`u`. Check the central keymap
  (`internal/app/keys.go`) before binding anything.
- Mouse input is gated while a modal is open; stale fetch results are
  discarded by guards in `internal/app`. Preserve both when touching routing.
- **`g`/`G` belong to bubbles/list** (go to start/end of the list): they are
  not in `internal/app/keys.go`; check it before binding them.
- **Label utente vs sistema (Piano 10)**: `msg.IsUserLabel` (`internal/msg`) is the only definition of a user label; `labelNames` and the label panel use it. System labels (`\Inbox`, `\Seen`, …) are atoms of STORE X-GM-LABELS, never shown as user labels. `Restore`, `AllMailIDs` and `ModifyLabels` are write methods and stay out of the MCP `Reader` (`TestReaderMethodSetIsReadOnly`).
- **Trash never uses a generic EXPUNGE**: `Trash` rejects servers with neither
  MOVE nor UIDPLUS, because go-imap beta.9's `Client.Move` fallback expunges
  the whole mailbox.
- **List results are dropped on a stale generation**: every non-silent load
  (folder switch, search, connect) bumps `Model.listGen`; a result whose
  generation, mailbox or query differs from the current one is discarded.
- **Clickable zones (Piano 15)**: links, buttons and attachment chips are `render.Zone`
  values that feed `LinkAt`/`LinkClick` in `internal/ui/thread/links.go`. Do not add a
  second click map. Display and href sanitisation for rendering is `cleanText`/`safeHref`
  in `internal/ui/render/link.go`; `internal/msg/richtext/sanitize.go` keeps a parse-side
  copy (`sanitizeText`, `sanitizeURL`): keep the two rule sets aligned.
- **Warn links need confirmation (Piano 15)**: a link whose visible text shows another
  domain (`richtext.DomainMismatch`, `Block.Warn`) opens only after `s` in the status bar
  (`linkAsk`, `internal/app/attachment_open.go`). Any new route that opens a URL from the
  body must pass the same check.
- **Rendering is not cached (Piano 15)**: the block model is built from `BodyHTML` at
  render time and never stored, so changing it needs no `schemaVersion` bump.
- `BodyHTML` is populated for every HTML part (multipart/alternative too):
  the `o` key depends on it.
- **Markdown rendering (goldmark)**: `mdRenderer` in `internal/mail/smtp/mime.go` has
  no `html.WithUnsafe`, so raw HTML is escaped. goldmark's default raw-HTML renderer
  emits a `<!-- raw HTML omitted -->` placeholder; `rawHTMLEscaper` replaces it with
  the escaped text at priority 100. In goldmark v1.8.7 the renderers are sorted
  ascending and the lowest priority value wins (default 1000): do not raise it.
  `TestBuildMIMEMarkdownRawHTMLAsEscapedText` guards it.
- **Gmail conversations (Piano 8)**: `ConversationMembers(mailbox, threadID)` lists a
  thread's messages in one mailbox and never reads All Mail; the row actions `a`, `#`
  and `v` call it. `Archive` and `Trash` refuse IDs in `[Gmail]/Tutti i messaggi`
  (role `all`) through `refuseAllMail`: an expunge or MOVE there deletes the message
  from the mail.
- **Gmail IDs are `uint64`** (`MessageRef.GmailID`, `ThreadID`): serialize them as
  decimal strings in JSON; values above 2^53 lose precision in JavaScript.
- **Conversation bodies are lazy**: the thread holds the bodies of expanded messages
  only. A body result carries the thread generation (`threadGen`) and the anchor ID,
  and a `bodyLoaded` for another generation is dropped. Keep both checks in
  `internal/app/model.go`.
- **Cache schema**: bump `schemaVersion` in `internal/mail/cache/cache.go` whenever
  `msg.Message` gains or changes a cached field, or old entries read as zero values.
  Piano 16 moved it to 4; the 3 to 4 migration (`migrate.go`) keeps the message bodies.
- **Snapshots are provisional (Piano 16, R1-R4)**: `mail.Snapshotter` is optional, not part
  of `MailStore`. Its rows and threads carry MessageIDs of an old epoch, so they are
  read-only until a fresh `ListConversations` replaces the list. Every action key goes
  through `refuseWhileProvisional` (`internal/app/provisional.go`): a new action key must be
  added to `isActionKey`. `mail.Guard` (`internal/mail/guard.go`) refuses any unconfirmed
  MessageID with `mail.ErrNotConfirmed` before the network; snapshot results never confirm IDs.
- **Reconcile by ThreadID + GmailID, never by UID or MessageID**: a UID is reused only
  with a new UIDVALIDITY. Use `freshRow` (`internal/app/provisional.go`). The IMAP store
  calls `Cache.NoteUIDValidity` (`internal/mail/imap/snapshot.go`), which drops the bodies
  and snapshots of a mailbox whose epoch changed (R3).
- **Wrappers forward `Snapshotter`**: `tracestore` and `mail.Guard` forward it as they do
  `GmailExt`. The Mock does not implement it, so demo mode has no snapshots.
- **LRU touches are buffered**: reads record touches in memory (`pending`, `lru.go`) and
  write them at the next write or at `Close`. `Close` compacts only above 4 MiB with more
  than half of the file free. The `has:attachment` post-filter writes no bodies and no touches
  (D16-T10).
- **Gated store methods**: a new `Store` method acquires `s.gate`; a method that calls
  another gated method passes `heldGate=true` (the gate is not reentrant, see
  `fetchMessage` in `internal/mail/imap/fetch.go`).
- **`Connect` is the only ctx-aware store path** (Piano 12a): go-imap beta.9 has
  no ctx API, and after the greeting its read loop waits with no deadline
  (`Client.read` calls `Decoder.EOF` before `readResponse` re-arms the 30 s).
  `dialSession` opens TCP, TLS and login itself and closes the socket when the
  ctx expires. The other ops still check only `ctx.Err()` at entry.
- **Rows always carry FETCH data** (Piano 12a): `gmailRefs` and `fetchRefs` skip
  the UIDs missing from the FETCH response (message expunged in between); `toRef`
  takes a non-nil buffer.
- **Trace steps** (Piano 12a): the SELECT and UID SEARCH of the read path go
  through `selectBox` and `uidSearch` (`internal/mail/imap/steps.go`), and LIST and
  FETCH open their step right before the command: a step opened after the command
  measures zero. The `step` events carry the folder role (`traceRole`, never the
  name). A read command added with a raw `c.Select`, `c.UIDSearch`, `c.List` or
  `c.Fetch` is invisible in the trace. Traced: the list, thread and body read path,
  the `select`, `search` and `fetch` of `Watch`, and the LIST that `listData` sends,
  which `UnreadCounts`, `Trash`, `Restore`, `SaveDraft` and `DeleteDraft` call too.
  Not traced (D12-T3): the STORE, MOVE and APPEND of mutations with their SELECT, the
  STATUS and SEARCH of `UnreadCounts`, the single-mailbox LIST of `ensureMailbox`,
  and `AllMailIDs`.
- **Text parts declare their `Content-Transfer-Encoding`** (`textPart`,
  `internal/mail/smtp/encoding.go`): `7bit`, or `quoted-printable` when the text
  has a byte above 127, a NUL or a line above 998 bytes. The standard
  `quotedprintable` writer does the encoding; to read the header back in a test
  use `NextRawPart` of `mime/multipart` (`NextPart` hides it on quoted-printable
  parts).
- **Pinned library APIs**: go-imap is `v2.0.0-beta.9`. Verify APIs against the
  source of the pinned version, not against docs or memory (e.g. `UIDExpunge`).
  bbolt sentinel errors live in `go.etcd.io/bbolt/errors`.

## Development workflow

Each feature follows: spec (`docs/superpowers/specs/`, when the design is new) →
task-by-task TDD plan (`docs/superpowers/plans/`) → implementation → **one**
independent review of the whole branch → fixes → merge to `main`. Reviews stay
light (Andrea's decision, 25 November 2026): no review per task and no re-review of
a fix wave, unless a fix has no test that fails without it. For non-trivial work,
write or update a plan there first. `.superpowers/sdd/` holds the local progress
ledger and is gitignored.

Email content is untrusted input: after any dependency bump run
`govulncheck ./...` (x/net HTML parsing via enmime is code-reaching).
