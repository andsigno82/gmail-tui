package mcpserver

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/andsigno82/gmail-tui/internal/msg"
)

// Piano 17, Task 3: il nome originale è input non fidato. Diventa solo un
// basename sicuro, corto e mai nascosto/riservato; le directory sono ignorate.
func TestSafeAttachmentName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"report.pdf", "report.pdf"},
		{"../../etc/passwd", "passwd"},
		{`..\..\windows\system32.dll`, "system32.dll"},
		{".env", "env"},
		{"", "allegato.bin"},
		{"NUL", "_NUL"},
		{"nul.txt", "_nul.txt"},
		{"a\x00b", "a_b"},
		{`a<>:"|?*b.txt`, "a_______b.txt"},
	}
	for _, tt := range tests {
		if got := safeAttachmentName(tt.in); got != tt.want {
			t.Errorf("safeAttachmentName(%q) = %q, atteso %q", tt.in, got, tt.want)
		}
	}
}

// Piano 17, Task 3: il file nasce dentro la root richiesta, con contenuto
// esatto, nome generato, file 0600 e directory 0700.
func TestWriteAttachmentCreatesConfinedFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gmail-tui")
	att := msg.Attachment{Filename: "../../etc/passwd", ContentType: "application/octet-stream", Size: 4}

	got, err := writeAttachment(root, att, []byte("data"))
	if err != nil {
		t.Fatalf("writeAttachment: %v", err)
	}
	if filepath.Dir(got.Path) != root {
		t.Fatalf("path fuori dalla root: %q", got.Path)
	}
	if got.Path != filepath.Join(root, got.Filename) {
		t.Errorf("path = %q, filename = %q", got.Path, got.Filename)
	}
	if !strings.HasSuffix(got.Filename, "-passwd") {
		t.Errorf("filename generato = %q, deve contenere il basename sanificato", got.Filename)
	}
	if strings.ContainsAny(got.Filename, `/\\`) || strings.HasPrefix(got.Filename, ".") {
		t.Errorf("filename non sicuro: %q", got.Filename)
	}
	if got.OriginalFilename != "passwd" || got.Size != 4 {
		t.Errorf("metadati file = %+v", got)
	}
	data, err := os.ReadFile(got.Path)
	if err != nil || string(data) != "data" {
		t.Fatalf("contenuto = %q, err %v", data, err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(got.Path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("modo file = %v, err %v", info.Mode().Perm(), err)
		}
		if info, err := os.Stat(root); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("modo directory = %v, err %v", info.Mode().Perm(), err)
		}
	}
}

// Piano 17, Task 3: due download dello stesso allegato producono due file: mai
// sovrascrittura, anche se il nome originale coincide.
func TestWriteAttachmentNeverOverwrites(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gmail-tui")
	att := msg.Attachment{Filename: "doc.pdf"}

	first, err := writeAttachment(root, att, []byte("uno"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := writeAttachment(root, att, []byte("due"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == second.Path {
		t.Fatalf("stesso path per due download: %q", first.Path)
	}
	data, err := os.ReadFile(first.Path)
	if err != nil || string(data) != "uno" {
		t.Fatalf("il secondo download ha alterato il primo: %q, %v", data, err)
	}
}

// Piano 17, Task 3: una root symlink o non directory è rifiutata.
func TestWriteAttachmentRejectsBadRoot(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := writeAttachment(link, msg.Attachment{Filename: "x"}, []byte("x")); err == nil {
		t.Fatal("root symlink accettata")
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("il download ha scritto nella target del symlink: entries %d, err %v", len(entries), err)
	}

	fileRoot := filepath.Join(base, "file")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeAttachment(fileRoot, msg.Attachment{Filename: "x"}, []byte("x")); err == nil {
		t.Fatal("root non-directory accettata")
	}
}

// Piano 17, Task 3: il cap è sul contenuto decoded; un allegato troppo grande
// non crea né la directory né un file parziale.
func TestWriteAttachmentRejectsOversize(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gmail-tui")
	big := make([]byte, maxAttachmentBytes+1)
	if _, err := writeAttachment(root, msg.Attachment{Filename: "big.bin"}, big); err == nil {
		t.Fatal("allegato oltre il cap accettato")
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("root creata per un allegato rifiutato: err %v", err)
	}
}

// Piano 17 review: come la cache, una root già esistente più permissiva viene
// riportata a 0700: anche i nomi degli allegati sono dati privati.
func TestWriteAttachmentTightensExistingRootPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permessi POSIX non applicabili")
	}
	root := filepath.Join(t.TempDir(), "gmail-tui")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := writeAttachment(root, msg.Attachment{Filename: "doc.pdf"}, []byte("x")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("modo root = %v, atteso 0700", info.Mode().Perm())
	}
}

type failingWriteCloser struct {
	writeErr, closeErr error
	closed             bool
}

func (f *failingWriteCloser) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(p), nil
}
func (f *failingWriteCloser) Close() error {
	f.closed = true
	return f.closeErr
}

// Piano 17, Task 3: l'errore di scrittura o chiusura chiude sempre il file e
// invoca la cleanup che rimuove il parziale dalla jail.
func TestWriteAllAndCloseCleansUpPartialOnError(t *testing.T) {
	writeErr := errors.New("disco pieno")
	for _, tc := range []struct {
		name               string
		writeErr, closeErr error
	}{
		{"write", writeErr, nil},
		{"close", nil, writeErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &failingWriteCloser{writeErr: tc.writeErr, closeErr: tc.closeErr}
			cleaned := false
			err := writeAllAndClose(w, []byte("x"), func() { cleaned = true })
			if !errors.Is(err, writeErr) {
				t.Fatalf("err = %v, atteso %v", err, writeErr)
			}
			if !w.closed {
				t.Error("file non chiuso dopo l'errore")
			}
			if !cleaned {
				t.Error("cleanup del file parziale non invocata")
			}
		})
	}
}
