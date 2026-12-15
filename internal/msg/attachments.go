package msg

import "github.com/jhillyerd/enmime"

// AttachmentPart è un allegato utile con i suoi bytes decodificati (Piano 17,
// Task 1): enmime separa metadati e contenuto nella Part, ma chi scarica un
// allegato ha bisogno di entrambi con lo stesso indice del parsing.
type AttachmentPart struct {
	Attachment Attachment
	Content    []byte
}

// UsefulAttachments filtra gli attachment grezzi di enmime con la stessa regola
// di Parse: le parti degeneri — senza filename, application/octet-stream e con
// corpo vuoto — sono saltate e gli indici sono rinumerati. È l'unica fonte della
// regola, condivisa dal parsing del messaggio e dal download IMAP.
func UsefulAttachments(env *enmime.Envelope) []AttachmentPart {
	out := make([]AttachmentPart, 0, len(env.Attachments))
	for _, part := range env.Attachments {
		if part.FileName == "" && part.ContentType == "application/octet-stream" && len(part.Content) == 0 {
			continue
		}
		idx := len(out)
		out = append(out, AttachmentPart{
			Attachment: Attachment{
				PartIndex:   idx,
				Filename:    part.FileName,
				ContentType: part.ContentType,
				Size:        int64(len(part.Content)),
			},
			Content: part.Content,
		})
	}
	return out
}
