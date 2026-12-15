package msg

import (
	"fmt"
	"io"
	"net/mail"
	"strings"

	"github.com/jhillyerd/enmime"
	"github.com/k3a/html2text"
)

// parser disattiva la down-conversione automatica HTML→testo di enmime
// (comportamento introdotto in enmime v1.3.0): la regola corpo della spec
// richiede che text/plain vinca e che il fallback HTML passi dalla nostra
// conversione html2text, con HasHTML=true.
var parser = enmime.NewParser(enmime.DisableTextConversion(true))

// ParseEnvelope legge una email MIME con il parser condiviso del package.
// Serve anche al download degli allegati: la configurazione di conversione deve
// restare unica (Piano 17 review).
func ParseEnvelope(raw io.Reader) (*enmime.Envelope, error) {
	return parser.ReadEnvelope(raw)
}

// Parse normalizza una email MIME grezza in Message.
// Regola corpo (spec): text/plain vince; se solo HTML → HasHTML=true
// e BodyText = conversione HTML→testo. BodyHTML invece è popolato SEMPRE
// che il MIME contenga una parte HTML, anche con parte testuale.
// Un allegato non decodificabile non fallisce il messaggio: viene saltato.
func Parse(id MessageID, raw io.Reader) (*Message, error) {
	env, err := ParseEnvelope(raw)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", id, err)
	}
	m := &Message{Ref: MessageRef{
		ID:      id,
		Subject: env.GetHeader("Subject"),
	}}
	m.Ref.From = displayAddr(env, "From")
	m.To = addrList(env, "To")
	m.Cc = addrList(env, "Cc")
	m.Bcc = addrList(env, "Bcc") // Piano 9, Task 4: solo nelle bozze
	m.ToDisplay = displayList(env, "To")
	m.CcDisplay = displayList(env, "Cc")
	m.BccDisplay = displayList(env, "Bcc")
	if d, err := mail.ParseDate(env.GetHeader("Date")); err == nil {
		m.Ref.Date = d
	}
	switch {
	case strings.TrimSpace(env.Text) != "":
		m.BodyText = env.Text
	case strings.TrimSpace(env.HTML) != "":
		m.HasHTML = true
		m.BodyHTML = env.HTML // originale, per "apri nel browser" (Task 5)
		m.BodyText = html2text.HTML2Text(env.HTML)
	}
	// BodyHTML riceve l'HTML originale SEMPRE che il MIME contenga una parte
	// HTML, anche quando text/plain vince come corpo (multipart/alternative):
	// senza, `o` non partirebbe per la forma dominante della posta reale.
	// HasHTML resta invece true SOLO per i messaggi solo-HTML (regola sopra).
	if strings.TrimSpace(env.HTML) != "" {
		m.BodyHTML = env.HTML
	}
	for _, part := range UsefulAttachments(env) {
		m.Attachments = append(m.Attachments, part.Attachment)
	}
	return m, nil
}

// displayAddr rende "Nome <addr>" (o l'indirizzo nudo) dal header.
func displayAddr(env *enmime.Envelope, header string) string {
	addrs, err := env.AddressList(header)
	if err != nil || len(addrs) == 0 {
		return env.GetHeader(header)
	}
	a := addrs[0]
	if a.Name != "" {
		return a.Name + " <" + a.Address + ">"
	}
	return a.Address
}

// addrList estrae gli indirizzi di un header come stringhe.
func addrList(env *enmime.Envelope, header string) []string {
	addrs, err := env.AddressList(header)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.Address)
	}
	return out
}

// displayList rende gli indirizzi di un header nella forma "Nome <indirizzo>"
// (Fix review, ripresa bozze); il nome con caratteri speciali è quotato come da
// RFC 5322. Senza nome resta l'indirizzo nudo.
func displayList(env *enmime.Envelope, header string) []string {
	addrs, err := env.AddressList(header)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		switch {
		case a.Name == "":
			out = append(out, a.Address)
		case strings.ContainsAny(a.Name, `,;:"<>()[]@\`):
			out = append(out, (&mail.Address{Name: a.Name, Address: a.Address}).String())
		default:
			out = append(out, a.Name+" <"+a.Address+">")
		}
	}
	return out
}
