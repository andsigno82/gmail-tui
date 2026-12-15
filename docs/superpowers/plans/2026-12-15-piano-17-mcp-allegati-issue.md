# gmail-tui — Piano 17: allegati via MCP e workflow mail → issue GitHub — Implementation Plan

> **For agentic workers:** branch `feat/piano-17-mcp-allegati-issue`. Leggere `AGENTS.md` e la spec `docs/superpowers/specs/2026-12-15-mcp-allegati-issue.md`. TDD vero: test rosso verificato prima dell'implementazione, commit per task, checkbox `- [ ]`.

**Goal:** aggiungere `download_attachment` confinato e prompt `draft_github_issue`, mantenendo la mailbox read-only e GitHub fuori dal server.

## Wave 1 — Backend

### Task 1: helper allegati condiviso

**Files:** `internal/msg/parse.go` o nuovo `internal/msg/attachments.go`, test.

- [x] RED: test che una parte degenere è saltata e gli indici degli allegati utili restano quelli di `msg.Parse`.
- [x] Fattorizzare filtro + conversione in una sola fonte usata da `msg.Parse` e IMAP.
- [x] GREEN → commit `refactor(msg): share useful attachment filtering`.

### Task 2: `FetchAttachment` in MailStore

**Files:** `internal/mail/store.go`, `internal/mail/mock.go`, `internal/mail/guard.go`, `internal/mail/imap/fetch.go`, `internal/trace/tracestore/store.go`, test.

- [x] RED: IMAP in-process restituisce bytes+metadati, non imposta `\Seen`, errore fuori range.
- [x] RED: `SaveAttachment` continua a passare i test esistenti dopo il refactor.
- [x] RED: Mock copia i bytes; Guard rifiuta ID non confermati; tracestore inoltra/traccia senza contenuti.
- [x] Implementare `FetchAttachment` e il refactor di `SaveAttachment`.
- [x] GREEN → commit `feat(mail): read-only FetchAttachment backend operation`.

## Wave 2 — Download MCP sicuro

### Task 3: writer confinato

**Files:** `internal/mcpserver/attachments.go`, `internal/mcpserver/attachments_test.go`.

- [x] RED: filename traversal/control/hidden/riservati sanificati; path sempre nella root.
- [x] RED: file `0600`, directory `0700` dove supportato; due download non si sovrascrivono.
- [x] RED: root symlink rifiutata; errore non lascia file parziale; payload >50 MiB rifiutato.
- [x] Implementare writer con `os.Root`, `O_CREATE|O_EXCL`, timestamp+random crittografico.
- [x] GREEN → commit `feat(mcpserver): confined attachment writer`.

### Task 4: tool `download_attachment` e indice nei metadati

**Files:** `internal/mcpserver/reader.go`, `tools.go`, `budget.go`, test di tools/budget/security/write_ops.

- [ ] RED: `read_message`/`read_thread` espongono `attachment_index`; budget ≤64 KB aggiornato.
- [ ] RED: `tools/list` contiene esattamente i 5 tool esistenti + `download_attachment`.
- [ ] RED: download scrive nella root iniettata, non espone bytes/base64, output wrapped untrusted.
- [ ] RED: `attachment_index` assente/negativo/fuori range non scarica il primo allegato.
- [ ] RED: annotazioni download non-read-only/additive; altri tool invariati; mailbox invariata; segreti redatti.
- [ ] Implementare e aggiornare method-set chiuso del `Reader`: include `FetchAttachment`, mai `SaveAttachment`.
- [ ] GREEN → commit `feat(mcpserver): download attachments into a confined local directory`.

## Wave 3 — Prompt issue e documentazione

### Task 5: prompt `draft_github_issue`

**Files:** `internal/mcpserver/prompts.go`, `prompts_test.go`, `server.go`.

- [ ] RED: `prompts/list` contiene esattamente `draft_github_issue`.
- [ ] RED: `id` obbligatorio; `repo` opzionale validato; newline/control chars rifiutati.
- [ ] RED: `prompts/get` non connette/legge/scarica e non esegue rete o processi.
- [ ] RED: testo con mail non fidata, repo da confermare/chiedere, bozza prima, `gh` esterno, niente upload automatico, redazione dati.
- [ ] GREEN → commit `feat(mcpserver): draft GitHub issue prompt`.

### Task 6: confini e documentazione

**Files:** `internal/mcpserver/server.go`, `isolamento_test.go`, `security_test.go`, `README.md`, `SECURITY.md`, `CHANGELOG.md`, `ROADMAP.md`, `AGENTS.md`, `docs/smoke-checklist.md`.

- [ ] Istruzioni server: read-only sulla mailbox; copie locali solo nella jail; niente issue/GitHub dal server.
- [ ] Test statico: niente `os/exec`, client GitHub o `net/http` diretti in `internal/mcpserver` per il workflow issue.
- [ ] README: tool, cap, jail, persistenza file, prompt, annotazioni e workflow.
- [ ] SECURITY: jail nel threat model, allegati attivi, file persistenti, rischio privacy issue.
- [ ] CHANGELOG/ROADMAP/AGENTS/smoke checklist aggiornati.
- [ ] Commit `docs: MCP attachment downloads and GitHub issue workflow`.

## Wave 4 — Gate e handoff

### Task 7: gate finali

- [ ] `go build ./...`
- [ ] `go vet ./...`
- [ ] `go test -race ./...`
- [ ] `golangci-lint run ./...`
- [ ] `govulncheck ./...`
- [ ] `CGO_ENABLED=0 go build ./...`
- [ ] `grep -rn "go-imap" internal --include="*.go" -l | grep -v internal/mail/imap` non stampa nulla.
- [ ] Review indipendente del branch e correzioni.

### Task 8: binario Devin

Devin punta a `/Users/andrea/.local/bin/gmail-tui` (oggi 0.2.0). Dopo merge/build e solo con conferma esplicita di Andrea:

- [ ] reinstallare/copiare il nuovo binario in quel percorso;
- [ ] verificare handshake MCP; può servire una nuova sessione Devin.

## Rischi coperti obbligatoriamente dai test

- path traversal, symlink, overwrite, permessi, file parziali, dimensione;
- `attachment_index` assente interpretato come zero;
- contenuto allegato che esce inline invece che su file;
- modifica `\Seen` o altra scrittura mailbox;
- segreti in output;
- repository tratto dalla mail come autorità invece che indizio;
- pubblicazione automatica di allegati o dati privati in issue.
