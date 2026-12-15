package mail

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/andsigno82/gmail-tui/internal/msg"
)

// Mock è un MailStore in-memory per i test della UI e della logica.
// Campo Err non-nil: ogni chiamata fallisce (injection per test errori).
type Mock struct {
	mu        sync.Mutex
	Msgs      []*msg.Message
	Sent      []msg.Outgoing
	Err       error
	Mailboxes []Mailbox // nil = default (INBOX + cestino Gmail), cfr. defaultMailboxes
	Raw       map[msg.MessageID]map[int][]byte
	changes   chan Change
	// NoGmail simula un server senza X-GM-EXT-1 (Piano 10, Task 4): AllMailIDs
	// fallisce e le label sono cartelle (cfr. ModifyLabels). Zero = Gmail.
	NoGmail bool
}

// defaultMailboxes sono le cartelle del Mock se Mailboxes è nil (Piano 7, Task 1).
var defaultMailboxes = []Mailbox{
	{Name: "INBOX", Role: "inbox"},
	{Name: "[Gmail]/Drafts", Role: "drafts"}, // Piano 9, Task 2: cartella Bozze
	{Name: "[Gmail]/Trash", Role: "trash"},
}

// Mock implementa MailStore a compile time (conformance assert).
var _ MailStore = (*Mock)(nil)

// Emit invia un change a tutti i watcher (per i test).
func (m *Mock) Emit(c Change) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	select {
	case m.changes <- c:
	default: // watcher lento: l'evento si perde, la UI farà re-list
	}
}

func (m *Mock) init() {
	if m.changes == nil {
		m.changes = make(chan Change, 16)
	}
}

func (m *Mock) fail() error { return m.Err }

// GmailExt dice se il Mock parla X-GM-EXT-1: no con NoGmail (capability dello store,
// come lo Store IMAP; Piano 10, Task 7).
func (m *Mock) GmailExt() bool { return !m.NoGmail }

// Connect implementa MailStore.
func (m *Mock) Connect(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Err
}

// ListMessages implementa MailStore: data desc + offset/limit.
func (m *Mock) ListMessages(_ context.Context, q msg.Query, pg Page) ([]msg.MessageRef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	// Piano 7, Task 1: la mailbox è q.Label (Label vuota = INBOX), come nel backend IMAP.
	eff, err := effectiveQuery(q) // Piano 8, Task 5: Raw simulato
	if err != nil {
		return nil, err
	}
	mailbox := eff.Label
	if mailbox == "" {
		mailbox = "INBOX"
	}
	refs := make([]msg.MessageRef, 0, len(m.Msgs))
	for _, mm := range m.Msgs {
		if inMailbox(mm.Ref.ID, mailbox) && matches(eff, mm) {
			refs = append(refs, mm.Ref)
		}
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Date.After(refs[j].Date) })
	if pg.Limit == 0 {
		pg.Limit = 50
	}
	if pg.Offset >= len(refs) {
		return nil, nil
	}
	end := pg.Offset + pg.Limit
	if end > len(refs) {
		end = len(refs)
	}
	return refs[pg.Offset:end], nil
}

// FetchMessage implementa MailStore (copia difensiva).
func (m *Mock) FetchMessage(_ context.Context, id msg.MessageID) (*msg.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	for _, mm := range m.Msgs {
		if mm.Ref.ID == id {
			cp := *mm
			cp.To = append([]string(nil), mm.To...)
			cp.Cc = append([]string(nil), mm.Cc...)
			cp.Attachments = append([]msg.Attachment(nil), mm.Attachments...)
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("messaggio %s non trovato: %w", id, ErrMessageNotFound)
}

// Search implementa MailStore: stesso filtro di ListMessages, senza pagine.
func (m *Mock) Search(ctx context.Context, q msg.Query) ([]msg.MessageRef, error) {
	return m.ListMessages(ctx, q, Page{Limit: 1000})
}

// MarkRead implementa MailStore.
func (m *Mock) MarkRead(_ context.Context, ids []msg.MessageID, read bool) error {
	ids = append([]msg.MessageID(nil), ids...) // copia: il chiamante può riusare la slice
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	for _, mm := range m.Msgs {
		for _, id := range ids {
			if mm.Ref.ID == id {
				mm.Ref.Unread = !read
			}
		}
	}
	m.init()
	select {
	case m.changes <- Change{Kind: ChangeFlags, IDs: ids}:
	default:
	}
	return nil
}

// Archive implementa MailStore: rimuove dalla lista (via da INBOX).
func (m *Mock) Archive(_ context.Context, ids []msg.MessageID) error {
	ids = append([]msg.MessageID(nil), ids...) // copia: il chiamante può riusare la slice
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	kept := m.Msgs[:0]
	for _, mm := range m.Msgs {
		drop := false
		for _, id := range ids {
			if mm.Ref.ID == id {
				drop = true
			}
		}
		if !drop {
			kept = append(kept, mm)
		}
	}
	m.Msgs = kept
	m.init()
	select {
	case m.changes <- Change{Kind: ChangeFlags, IDs: ids}:
	default:
	}
	return nil
}

// Star implementa MailStore.
func (m *Mock) Star(_ context.Context, ids []msg.MessageID, on bool) error {
	ids = append([]msg.MessageID(nil), ids...) // copia: il chiamante può riusare la slice
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	for _, mm := range m.Msgs {
		for _, id := range ids {
			if mm.Ref.ID == id {
				mm.Ref.Starred = on
			}
		}
	}
	m.init()
	select {
	case m.changes <- Change{Kind: ChangeFlags, IDs: ids}:
	default:
	}
	return nil
}

// ApplyLabel implementa MailStore: no-op nel mock (le label sono IMAP-only).
func (m *Mock) ApplyLabel(_ context.Context, ids []msg.MessageID, _ string, _ bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = ids
	return m.fail()
}

// attachmentLocked cerca l'allegato usando i contenuti in m.Raw e, se il
// messaggio li ha, i metadati corrispondenti. Il lock è del chiamante.
func (m *Mock) attachmentLocked(id msg.MessageID, index int) (msg.Attachment, []byte, error) {
	data, ok := m.Raw[id][index]
	if !ok {
		return msg.Attachment{}, nil, fmt.Errorf("allegato %s/%d non trovato", id, index)
	}
	att := msg.Attachment{PartIndex: index, Size: int64(len(data))}
	for _, mm := range m.Msgs {
		if mm.Ref.ID != id {
			continue
		}
		for _, a := range mm.Attachments {
			if a.PartIndex == index {
				att = a
			}
		}
	}
	return att, append([]byte(nil), data...), nil
}

// FetchAttachment implementa MailStore con una copia difensiva dei bytes.
func (m *Mock) FetchAttachment(_ context.Context, id msg.MessageID, index int) (msg.Attachment, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return msg.Attachment{}, nil, m.Err
	}
	return m.attachmentLocked(id, index)
}

// SaveAttachment implementa MailStore usando i contenuti in m.Raw.
func (m *Mock) SaveAttachment(_ context.Context, id msg.MessageID, part int, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	_, data, err := m.attachmentLocked(id, part)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Send implementa MailStore: registra in Sent.
func (m *Mock) Send(_ context.Context, out msg.Outgoing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.Sent = append(m.Sent, out)
	return nil
}

// ListMailboxes implementa MailStore (Piano 7, Task 1).
func (m *Mock) ListMailboxes(context.Context) ([]Mailbox, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	return append([]Mailbox(nil), m.mailboxes()...), nil
}

// UnreadCounts implementa MailStore (Piano 15, Task 2, Task 17): conta per
// cartella i messaggi non letti, con la stessa appartenenza di ListMessages
// (prefisso "MAILBOX:" dell'ID). Ogni cartella ha una voce, anche a zero.
func (m *Mock) UnreadCounts(context.Context) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	out := make(map[string]int, len(m.mailboxes()))
	for _, b := range m.mailboxes() {
		out[b.Name] = 0
	}
	for _, mm := range m.Msgs {
		if !mm.Ref.Unread {
			continue
		}
		if box, _, err := mm.Ref.ID.Split(); err == nil {
			if _, ok := out[box]; ok {
				out[box]++
			}
		}
	}
	return out, nil
}

// Trash implementa MailStore: sposta gli id nel cestino con un nuovo ID nel
// prefisso del cestino. Valida TUTTI gli id prima di agire (niente azioni
// parziali, come il Trash IMAP).
func (m *Mock) Trash(_ context.Context, ids []msg.MessageID) ([]msg.MessageID, error) {
	ids = append([]msg.MessageID(nil), ids...) // copia: il chiamante può riusare la slice
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	trash, ok := trashBox(m.mailboxes())
	if !ok {
		return nil, fmt.Errorf("cestino non trovato")
	}

	seen := make(map[msg.MessageID]bool, len(ids))
	var targets []*msg.Message
	for _, id := range ids {
		if seen[id] {
			continue // id duplicato: un solo spostamento
		}
		seen[id] = true
		if inMailbox(id, trash) {
			return nil, fmt.Errorf("messaggio %s già nel cestino", id)
		}
		mm := m.find(id)
		if mm == nil {
			return nil, fmt.Errorf("messaggio %s non trovato: %w", id, ErrMessageNotFound)
		}
		targets = append(targets, mm)
	}

	next := m.nextUID(trash)
	out := make([]msg.MessageID, 0, len(targets))
	for _, mm := range targets {
		mm.Ref.ID = msg.NewID(trash, next)
		out = append(out, mm.Ref.ID)
		next++
	}
	m.init()
	select {
	case m.changes <- Change{Kind: ChangeFlags, IDs: ids}:
	default:
	}
	return out, nil
}

// mailboxes restituisce le cartelle configurate, o il default se Mailboxes è nil.
func (m *Mock) mailboxes() []Mailbox {
	if m.Mailboxes != nil {
		return m.Mailboxes
	}
	return defaultMailboxes
}

// find restituisce il messaggio con quell'ID, o nil.
func (m *Mock) find(id msg.MessageID) *msg.Message {
	for _, mm := range m.Msgs {
		if mm.Ref.ID == id {
			return mm
		}
	}
	return nil
}

// nextUID restituisce il primo UID libero nella mailbox (max + 1), come
// farebbe IMAP assegnando un UID nuovo al messaggio spostato.
func (m *Mock) nextUID(mailbox string) uint32 {
	var maxUID uint32
	for _, mm := range m.Msgs {
		if box, uid, err := mm.Ref.ID.Split(); err == nil && box == mailbox && uid > maxUID {
			maxUID = uid
		}
	}
	return maxUID + 1
}

// trashBox restituisce il nome della mailbox con ruolo trash.
func trashBox(boxes []Mailbox) (string, bool) {
	for _, b := range boxes {
		if b.Role == "trash" {
			return b.Name, true
		}
	}
	return "", false
}

// inMailbox dice se l'ID appartiene alla mailbox (prefisso "MAILBOX:").
func inMailbox(id msg.MessageID, mailbox string) bool {
	box, _, err := id.Split()
	return err == nil && box == mailbox
}

// Watch implementa MailStore.
func (m *Mock) Watch(context.Context) (<-chan Change, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	return m.changes, nil
}

// matches applica msg.Query a un messaggio (case-insensitive).
func matches(q msg.Query, m *msg.Message) bool {
	if q.Unread && !m.Ref.Unread {
		return false
	}
	if q.Starred && !m.Ref.Starred {
		return false
	}
	if q.HasAttachment && len(m.Attachments) == 0 {
		return false
	}
	if q.From != "" && !strings.Contains(strings.ToLower(m.Ref.From), strings.ToLower(q.From)) {
		return false
	}
	if q.To != "" && !containsAny(m.To, q.To) {
		return false
	}
	if q.Text != "" {
		hay := strings.ToLower(m.Ref.Subject + " " + m.Ref.From + " " + m.BodyText)
		if !strings.Contains(hay, strings.ToLower(q.Text)) {
			return false
		}
	}
	return true
}

func containsAny(addrs []string, want string) bool {
	for _, a := range addrs {
		if strings.Contains(strings.ToLower(a), strings.ToLower(want)) {
			return true
		}
	}
	return false
}
