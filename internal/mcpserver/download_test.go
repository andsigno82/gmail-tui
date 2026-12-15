package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andsigno82/gmail-tui/internal/mail"
	"github.com/andsigno82/gmail-tui/internal/msg"
)

// attachmentMock prepara un messaggio con un allegato i cui bytes vivono in Raw.
func attachmentMock(filename string, data []byte) *mail.Mock {
	m1 := msgAt(1, "s", "corpo")
	m1.Attachments = []msg.Attachment{{PartIndex: 0, Filename: filename, ContentType: "application/pdf", Size: int64(len(data))}}
	return &mail.Mock{
		Msgs: []*msg.Message{m1},
		Raw:  map[msg.MessageID]map[int][]byte{m1.Ref.ID: {0: data}},
	}
}

// Piano 17, Task 4: download_attachment scrive solo nella DownloadDir iniettata
// e restituisce path/metadati, mai bytes né base64.
func TestDownloadAttachmentWritesFileInRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "download-root")
	payload := []byte("contenuto-allegato-privato")
	cs := connect(t, attachmentMock("../../fattura.pdf", payload), Options{Version: "test", DownloadDir: root})

	res := call(t, cs, "download_attachment", map[string]any{"id": "INBOX:1", "attachment_index": 0})
	_, data := unwrap(t, res)
	path, _ := data["path"].(string)
	if path == "" || filepath.Dir(path) != root {
		t.Fatalf("path = %q fuori dalla root %q", path, root)
	}
	if data["attachment_index"] != float64(0) || data["original_filename"] != "fattura.pdf" || data["content_type"] != "application/pdf" {
		t.Errorf("metadati risultato = %v", data)
	}
	filename, _ := data["filename"].(string)
	if filename == "" || !strings.HasSuffix(filename, "-fattura.pdf") || filename == "fattura.pdf" {
		t.Errorf("filename generato inatteso: %q", filename)
	}
	if data["size"] != float64(len(payload)) {
		t.Errorf("size = %v, attesa %d", data["size"], len(payload))
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("file = %q, err %v", got, err)
	}
	text := resultText(res)
	if strings.Contains(text, string(payload)) || strings.Contains(text, "base64") {
		t.Fatalf("il risultato espone contenuto o encoding dell'allegato: %s", text)
	}
}

// Piano 17, Task 4: attachment_index è obbligatorio esplicitamente; il suo zero
// non significa mai "primo allegato" quando il campo manca.
func TestDownloadAttachmentRequiresExplicitIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "download-root")
	cs := connect(t, attachmentMock("doc.pdf", []byte("x")), Options{Version: "test", DownloadDir: root})

	for _, args := range []map[string]any{
		{"id": "INBOX:1"},
		{"id": "INBOX:1", "attachment_index": -1},
		{"id": "INBOX:1", "attachment_index": 1},
		{"id": "non-valido", "attachment_index": 0},
	} {
		if res := call(t, cs, "download_attachment", args); !res.IsError {
			t.Errorf("args %v: atteso IsError", args)
		}
	}
	entries, err := os.ReadDir(root)
	if err == nil && len(entries) != 0 {
		t.Fatalf("download invalidi hanno scritto file: %d", len(entries))
	}
}

// Piano 17, Task 4: lo schema dichiara id e attachment_index required, così il
// client non può scoprire solo a runtime che l'indice è obbligatorio.
func TestDownloadAttachmentSchemaRequiresIndex(t *testing.T) {
	cs := connect(t, &mail.Mock{}, Options{Version: "test"})
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "download_attachment" {
			continue
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		var hasID, hasIndex bool
		for _, name := range schema.Required {
			hasID = hasID || name == "id"
			hasIndex = hasIndex || name == "attachment_index"
		}
		if !hasID || !hasIndex {
			t.Fatalf("required = %v, attesi id e attachment_index; schema %s", schema.Required, raw)
		}
		return
	}
	t.Fatal("download_attachment non registrato")
}

type fetchSecretReader struct {
	Reader
	secret string
}

func (r *fetchSecretReader) FetchAttachment(context.Context, msg.MessageID, int) (msg.Attachment, []byte, error) {
	return msg.Attachment{}, nil, errors.New("imap login " + r.secret)
}

// Piano 17, Task 4: anche un errore specifico di FetchAttachment passa dalla
// redazione dei segreti prima di uscire nel risultato del tool.
func TestDownloadAttachmentRedactsFetchSecret(t *testing.T) {
	const secret = "pw-allegato-SEGRETO"
	base := attachmentMock("doc.pdf", []byte("x"))
	cs := connect(t, &fetchSecretReader{Reader: base, secret: secret}, Options{Version: "test", Secrets: []string{secret}, DownloadDir: filepath.Join(t.TempDir(), "downloads")})

	res := call(t, cs, "download_attachment", map[string]any{"id": "INBOX:1", "attachment_index": 0})
	if !res.IsError {
		t.Fatal("atteso IsError")
	}
	if txt := resultText(res); strings.Contains(txt, secret) || !strings.Contains(txt, "***") {
		t.Fatalf("errore non redatto: %q", txt)
	}
}

// Piano 17 review: un id malformato è rifiutato prima della connessione lazy,
// come in read_message: input invalido non deve causare un round-trip IMAP.
func TestDownloadAttachmentRejectsInvalidIDBeforeConnect(t *testing.T) {
	cr := &countingReader{Reader: attachmentMock("doc.pdf", []byte("x"))}
	cs := connect(t, cr, Options{Version: "test", DownloadDir: filepath.Join(t.TempDir(), "downloads")})

	res := call(t, cs, "download_attachment", map[string]any{"id": "non-valido", "attachment_index": 0})
	if !res.IsError {
		t.Fatal("atteso IsError per id malformato")
	}
	if cr.connects != 0 {
		t.Fatalf("Connect chiamate = %d, attese 0 per input invalido", cr.connects)
	}
}
