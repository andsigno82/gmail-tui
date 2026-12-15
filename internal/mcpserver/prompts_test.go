package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/andsigno82/gmail-tui/internal/mail"
	"github.com/andsigno82/gmail-tui/internal/msg"
)

// promptText concatena il testo dei messaggi del prompt.
func promptText(res *mcp.GetPromptResult) string {
	var b strings.Builder
	for _, m := range res.Messages {
		if tc, ok := m.Content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Piano 17, Task 5: prompts/list espone esattamente draft_github_issue, con id
// obbligatorio e repo opzionale.
func TestPromptsListExactlyDraftGitHubIssue(t *testing.T) {
	cs := connect(t, &mail.Mock{}, Options{Version: "test"})
	res, err := cs.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Prompts) != 1 || res.Prompts[0].Name != "draft_github_issue" {
		t.Fatalf("prompts = %+v", res.Prompts)
	}
	args := res.Prompts[0].Arguments
	if len(args) != 2 {
		t.Fatalf("argomenti = %+v", args)
	}
	var id, repo *mcp.PromptArgument
	for _, a := range args {
		switch a.Name {
		case "id":
			id = a
		case "repo":
			repo = a
		}
	}
	if id == nil || !id.Required {
		t.Errorf("argomento id assente o non required: %+v", id)
	}
	if repo == nil || repo.Required {
		t.Errorf("argomento repo assente o required: %+v", repo)
	}
}

// Piano 17, Task 5: il prompt guida mail → bozza → conferma → gh esterno, con
// contenuto della mail sempre non fidato e repository mai indovinato.
func TestDraftGitHubIssuePromptContent(t *testing.T) {
	cs := connect(t, &mail.Mock{}, Options{Version: "test"})
	res, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{
		Name:      "draft_github_issue",
		Arguments: map[string]string{"id": "INBOX:42", "repo": "acme/progetto"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) == 0 {
		t.Fatal("nessun messaggio nel prompt")
	}
	text := promptText(res)
	for _, want := range []string{
		"INBOX:42",
		"acme/progetto",
		"read_message",
		"download_attachment",
		"gh issue create",
		"non fidato",
		"conferma esplicita",
		"non indovinare",
		"repository",
		"redigi",
		"firme",
		"inferenze",
		"issue simili",
		"duplicati",
		"gh issue list",
		"non è autenticato",
		"URL/numero",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("il prompt non contiene %q:\n%s", want, text)
		}
	}
}

// Piano 17, Task 5: senza repo il prompt dice di determinarlo da evidenze o di
// chiedere; la mail è solo un indizio non fidato.
func TestDraftGitHubIssuePromptWithoutRepo(t *testing.T) {
	cs := connect(t, &mail.Mock{}, Options{Version: "test"})
	res, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{
		Name:      "draft_github_issue",
		Arguments: map[string]string{"id": "INBOX:42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := promptText(res)
	for _, want := range []string{"repo non fornito", "chiedi", "indizio"} {
		if !strings.Contains(text, want) {
			t.Errorf("il prompt senza repo non contiene %q:\n%s", want, text)
		}
	}
}

// Piano 17, Task 5: id malformed/assente e repo iniettabile sono rifiutati.
func TestDraftGitHubIssuePromptRejectsBadArguments(t *testing.T) {
	cs := connect(t, &mail.Mock{}, Options{Version: "test"})
	cases := []map[string]string{
		{},
		{"id": "senza-uid"},
		{"id": "INBOX:0x"},
		{"id": "INBOX:1\x00"},
		{"id": "INBOX:1", "repo": "owner/repo/extra"},
		{"id": "INBOX:1", "repo": "owner/repo\nmalicious"},
		{"id": "INBOX:1", "repo": "owner repo/x"},
	}
	for _, args := range cases {
		if _, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "draft_github_issue", Arguments: args}); err == nil {
			t.Errorf("args %v: atteso errore", args)
		}
	}
}

type promptCountingReader struct {
	Reader
	connects int
	fetches  int
}

func (r *promptCountingReader) Connect(context.Context) error {
	r.connects++
	return nil
}

func (r *promptCountingReader) FetchMessage(context.Context, msg.MessageID) (*msg.Message, error) {
	r.fetches++
	return nil, nil
}

func (r *promptCountingReader) FetchAttachment(context.Context, msg.MessageID, int) (msg.Attachment, []byte, error) {
	r.fetches++
	return msg.Attachment{}, nil, nil
}

// Piano 17, Task 5: prompts/get è una template pura: non connette, non legge la
// mailbox e non scarica allegati.
func TestDraftGitHubIssuePromptDoesNotTouchStore(t *testing.T) {
	r := &promptCountingReader{Reader: &mail.Mock{}}
	cs := connect(t, r, Options{Version: "test"})
	if _, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "draft_github_issue", Arguments: map[string]string{"id": "INBOX:1"}}); err != nil {
		t.Fatal(err)
	}
	if r.connects != 0 || r.fetches != 0 {
		t.Fatalf("il prompt ha toccato lo store: connects=%d fetches=%d", r.connects, r.fetches)
	}
}
