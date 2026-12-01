# gmail-tui demo tape — regenerate the README GIF with:
#
#   vhs docs/demo.tape
#
# Requires: vhs (brew install vhs), Go 1.26+. The tape never touches the real
# config: it builds a throwaway binary and runs it with HOME pointed at a
# dedicated directory ($HOME/.local/share/vhs-home), wiped on every run.
#
# Shows: first-run wizard → demo mode, conversation list with label chips and
# unread counts, rich HTML rendering (button, ⚠ link), live theme switch,
# compose with markdown, send confirmation and the undo-send toast.

Output docs/demo.gif

Require go

Set Shell bash
Set FontSize 17
Set Width 1200
Set Height 700
Set Theme "Catppuccin Mocha"
Set Padding 28
Set TypingSpeed 25ms

Hide
Type "rm -rf $HOME/.local/share/vhs-home && mkdir -p $HOME/.local/share/vhs-home"
Enter
Type "go build -o /tmp/gmail-tui-demo ./cmd/gmail-tui"
Enter
Sleep 15s
Type "export HOME=$HOME/.local/share/vhs-home"
Enter
Type "clear"
Enter
Sleep 500ms
Show

Sleep 1500ms

# No config, no password: the first-run wizard greets us.
Type "/tmp/gmail-tui-demo"
Enter
Sleep 3500ms

# s skips the setup → demo mode with seeded mail and a banner.
Type "s"
Sleep 3500ms

# Browse the conversation list: label chips, unread markers, relative dates.
Type "j"
Sleep 500ms
Type "j"
Sleep 500ms
Type "j"
Sleep 500ms
Type "j"
Sleep 700ms

# Enter opens the newsletter: rich HTML rendering — button box, ⚠ link, list.
Enter
Sleep 4000ms

# :theme switches theme at runtime (immediate preview, persisted).
Type ":theme dracula"
Enter
Sleep 2800ms

Escape
Sleep 1000ms

# Compose a new message (c): To → Tab → Subject → Tab → markdown body.
Type "c"
Sleep 1500ms
Type "ada@example.com"
Sleep 400ms
Tab
Sleep 300ms
Type "Ciao da gmail-tui"
Sleep 400ms
Tab
Sleep 300ms
Type "**Markdown** in uscita"
Sleep 500ms

# Ctrl+S asks for confirmation, s sends: the undo-send toast appears.
Ctrl+S
Sleep 2000ms
Type "s"
Sleep 3000ms

# The message sits in Drafts for 5 seconds: u would bring the composer back.
Sleep 4000ms

# Back in the inbox: quit.
Type "q"
Sleep 1500ms
