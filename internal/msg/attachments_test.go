package msg

import (
	"strings"
	"testing"

	"github.com/jhillyerd/enmime"
)

// Piano 17, Task 1: il filtro delle parti utili è una sola fonte per Parse e
// per il download degli allegati. Le parti degeneri sono saltate e i contenuti
// restano accoppiati ai metadati con indici rinumerati.
func TestUsefulAttachmentsSkipsDegenerateAndRenumbers(t *testing.T) {
	env := &enmime.Envelope{Attachments: []*enmime.Part{
		{FileName: "", ContentType: "application/octet-stream", Content: nil},
		{FileName: "uno.pdf", ContentType: "application/pdf", Content: []byte("uno")},
		{FileName: "due.txt", ContentType: "text/plain", Content: []byte("due")},
	}}

	got := UsefulAttachments(env)
	if len(got) != 2 {
		t.Fatalf("parti utili = %d, attese 2", len(got))
	}
	for i, want := range []struct {
		name, ct, content string
	}{
		{"uno.pdf", "application/pdf", "uno"},
		{"due.txt", "text/plain", "due"},
	} {
		if got[i].Attachment.PartIndex != i {
			t.Errorf("parte %d: PartIndex = %d", i, got[i].Attachment.PartIndex)
		}
		if got[i].Attachment.Filename != want.name || got[i].Attachment.ContentType != want.ct {
			t.Errorf("parte %d: metadati = %+v", i, got[i].Attachment)
		}
		if string(got[i].Content) != want.content {
			t.Errorf("parte %d: contenuto = %q, atteso %q", i, got[i].Content, want.content)
		}
		if got[i].Attachment.Size != int64(len(want.content)) {
			t.Errorf("parte %d: size = %d", i, got[i].Attachment.Size)
		}
	}
}

// Piano 17 review: ParseEnvelope è la porta MIME condivisa dal download e deve
// mantenere DisableTextConversion, come Parse. Senza questa opzione enmime
// down-converte l'HTML dentro Envelope.Text.
func TestParseEnvelopeKeepsTextConversionDisabled(t *testing.T) {
	raw := "Content-Type: text/html; charset=utf-8\r\n\r\n<p>testo</p>"
	env, err := ParseEnvelope(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if env.Text != "" {
		t.Fatalf("Envelope.Text = %q: conversione automatica non disattivata", env.Text)
	}
}
