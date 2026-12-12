package sessionmap

import (
	"strings"
	"testing"
)

// Filter a collapsed tree whose entries were not stored in display order.
// Match an ancestor, erase an entire supplementary scalar, then select a leaf
// without letting terminal strings or pasted confirmations launch it.
func TestPickerUnicodeSearchAndSelection(t *testing.T) {
	s := sandbox(t)
	root := run(t, s, "add", "group", "Öffice")
	z := run(t, s, "add", "--parent", root, "local", "Zebra")
	run(t, s, "add", "--parent", root, "local", "Alpha")
	run(t, s, "bind", z, t.TempDir(), "--", "/bin/echo", "unicode-handoff-complete")
	p := startPane(t, s, "")
	p.until(t, "[+] Öffice")
	p.send(t, "/öf🦉")
	p.until(t, "No matches")
	p.send(t, "\x7f\r")
	p.until(t, "[-] Öffice")
	p.until(t, "Alpha")
	p.until(t, "Zebra")
	p.send(t, "jj\r")
	p.until(t, "UNCONFINED LOCAL LAUNCH")
	p.send(t, "\x1b]title;\r\x1b\\\x1b[200~\r\x1b[201~n")
	p.until(t, "ID "+z)
	p.send(t, "\r\r")
	p.until(t, "\x1b[?1049l")
	p.until(t, "unicode-handoff-complete")
	p.finish(t)
}

func TestPickerLocalReviewEscapesTerminalPayload(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "Quoted")
	run(t, s, "bind", id, t.TempDir(), "--", "/bin/echo", "\x1b]title\x07", "界")
	p := startPane(t, s, "")
	p.until(t, "ID "+id)
	p.send(t, "\r")
	review := p.until(t, "Enter: launch")
	if !strings.Contains(review, `argv: "/bin/echo" "\x1b]title\a" "\u754c"`) || strings.Contains(review, "\x1b]title") {
		t.Fatalf("unsafe or ambiguous argv display: %q", review)
	}
	p.send(t, "nq")
	p.finish(t)
}
