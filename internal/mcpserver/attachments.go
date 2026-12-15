package mcpserver

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/andsigno82/gmail-tui/internal/msg"
)

// Cap fisso del contenuto decodificato di un allegato (Piano 17): il fetch IMAP
// materializza il messaggio in memoria, quindi il MCP non accetta download più grandi.
const maxAttachmentBytes = 50 << 20 // 50 MiB

// defaultDownloadDir è la jail fissa degli allegati scaricati via MCP.
func defaultDownloadDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Downloads", "gmail-tui")
}

// attachmentFile descrive la copia locale scritta dal server.
type attachmentFile struct {
	Path             string
	Filename         string
	OriginalFilename string
	Size             int64
}

// safeAttachmentName riduce il filename del mittente a un basename breve e
// inoffensivo. Non è mai un path: separatori e controlli diventano "_", i nomi
// nascosti perdono i punti iniziali e i nomi device Windows sono prefissati.
func safeAttachmentName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = path.Base(name)
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsControl(r) || isInvisible(r) || strings.ContainsRune(`<>:"|?*`, r) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	name = strings.TrimSpace(b.String())
	name = strings.TrimLeft(name, ".")
	name = strings.TrimRight(name, " .")
	if name == "" {
		name = "allegato.bin"
	}
	stem := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	switch stem {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "_" + name
	}
	if out, truncated := Truncate(name, 80, 80); truncated {
		name = strings.TrimRight(out, " .")
	}
	if name == "" {
		name = "allegato.bin"
	}
	return name
}

// ensureDownloadRoot crea la jail al primo download e rifiuta symlink o file al
// suo posto. OpenRoot segue i symlink nel path della root, quindi il controllo
// Lstat è obbligatorio prima di aprirla.
func ensureDownloadRoot(root string) error {
	info, err := os.Lstat(root)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(root, 0o700); err != nil {
			return fmt.Errorf("creazione directory download: %w", err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("controllo directory download: %w", err)
	case info.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf("directory download %s: symlink rifiutato", root)
	case !info.IsDir():
		return fmt.Errorf("directory download %s: non è una directory", root)
	}
	// Come per la cache (D16-A4): la jail è dati privati anche nei nomi dei file;
	// una directory preesistente più permissiva è riportata a 0700.
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(root, 0o700); err != nil {
			return fmt.Errorf("permessi directory download: %w", err)
		}
	}
	return nil
}

// generatedAttachmentName compone timestamp UTC, random crittografico e basename
// sanificato. Il random evita collisioni e impedisce al mittente di prevedere il path.
func generatedAttachmentName(safe string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("nome allegato casuale: %w", err)
	}
	return time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:]) + "-" + safe, nil
}

// writeAllAndClose scrive data, chiude sempre e invoca cleanup se scrittura o
// chiusura falliscono. La cleanup rimuove il file parziale nella jail.
func writeAllAndClose(w io.WriteCloser, data []byte, cleanup func()) error {
	n, writeErr := w.Write(data)
	closeErr := w.Close()
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		cleanup()
	}
	return writeErr
}

// writeAttachment scrive data nella jail root con creazione esclusiva. Il nome
// è generato dal server: né il client MCP né il mittente scelgono il path.
// Errori dopo la creazione rimuovono il file parziale.
func writeAttachment(rootPath string, att msg.Attachment, data []byte) (attachmentFile, error) {
	if len(data) > maxAttachmentBytes {
		return attachmentFile{}, fmt.Errorf("allegato di %d byte oltre il limite di %d", len(data), maxAttachmentBytes)
	}
	if rootPath == "" {
		return attachmentFile{}, errors.New("directory download non configurata")
	}
	if err := ensureDownloadRoot(rootPath); err != nil {
		return attachmentFile{}, err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return attachmentFile{}, fmt.Errorf("apertura directory download: %w", err)
	}
	defer func() { _ = root.Close() }()

	safe := safeAttachmentName(att.Filename)
	var name string
	var f *os.File
	for range 3 {
		name, err = generatedAttachmentName(safe)
		if err != nil {
			return attachmentFile{}, err
		}
		f, err = root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		break
	}
	if err != nil {
		return attachmentFile{}, fmt.Errorf("creazione allegato locale: %w", err)
	}

	if err := writeAllAndClose(f, data, func() { _ = root.Remove(name) }); err != nil {
		return attachmentFile{}, fmt.Errorf("scrittura allegato locale: %w", err)
	}
	return attachmentFile{
		Path:             filepath.Join(rootPath, name),
		Filename:         name,
		OriginalFilename: safe,
		Size:             int64(len(data)),
	}, nil
}
