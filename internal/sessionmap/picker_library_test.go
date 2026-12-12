package sessionmap

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/shahzadlone/session-map/internal/nativepicker"
)

func TestPickerReviewedEditRejectsReplacedTarget(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "Initial")
	p := startPane(t, s, "")
	p.until(t, "ID "+id)
	p.send(t, "mrNew title\r")
	p.until(t, "Review library change")
	run(t, s, "rename", id, "Concurrent title")
	p.send(t, "\x1b[200~y\r\x1b[201~\ry")
	p.until(t, "map changed since display")
	p.send(t, "\x1b")
	p.until(t, "Session Map")
	p.send(t, "r")
	p.until(t, "Concurrent title")
	p.send(t, "mrNew title\ry\r")
	p.until(t, "Map saved. No session launched")
	p.send(t, "\x1b")
	p.until(t, "New title")
	p.send(t, "q")
	p.finish(t)
	tr, err := s.load()
	if err != nil || tr.Entries[tr.index(id)].Name != "New title" {
		t.Fatal(tr, err)
	}
}

func TestPickerFirstRunEditAndCollapsedRecovery(t *testing.T) {
	p := startPane(t, store{private: filepath.Join(t.TempDir(), "state", "session-map")}, "", "NO_COLOR=1")
	welcome := p.until(t, "Welcome to Session Map")
	if strings.Contains(welcome, "\x1b[1;36m") {
		t.Fatal("NO_COLOR welcome emitted styling", welcome)
	}
	p.send(t, "i")
	p.until(t, "Empty map")
	p.send(t, "mgTeam\r\ry")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "[+] Team")
	p.send(t, "mlChild\r1\ry")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "[+] Team")
	p.send(t, "o")
	p.until(t, "Recovery overview")
	p.send(t, "j\r")
	p.until(t, "Name: Child")
	p.until(t, "do not apply")
	p.send(t, "\x1b")
	frame := p.until(t, "> Child")
	if strings.Contains(frame, "\x1b[7m") {
		t.Fatal("NO_COLOR recovery selection emitted reverse video", frame)
	}
	p.send(t, "\x1b")
	p.until(t, "[+] Team")
	p.send(t, "q")
	p.finish(t)
}

func TestPickerReviewedBulkStaleAndApply(t *testing.T) {
	s := sandbox(t)
	file := filepath.Join(t.TempDir(), "candidate.json")
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(fmt.Sprintf(`{"version":1,"entries":[{"id":"00000000000000000000000000000001","kind":"group","name":%q}]}`, name)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("First")
	p := startPane(t, s, "")
	p.until(t, "Empty map")
	p.send(t, "b"+file+"\r")
	p.until(t, "Review SHA256:")
	p.until(t, "First")
	write("Second")
	p.send(t, "y")
	p.until(t, "Library request refused")
	tr, err := s.load()
	if err != nil || len(tr.Entries) != 0 {
		t.Fatal(tr, err)
	}
	p.send(t, "\x1b")
	p.until(t, "Empty map")
	p.send(t, "b"+file+"\r")
	p.until(t, "Second")
	p.send(t, "\x1b[200~y\r\x1b[201~\r")
	p.until(t, "Review library change")
	tr, err = s.load()
	if err != nil || len(tr.Entries) != 0 {
		t.Fatal("Enter or pasted approval applied import", tr, err)
	}
	p.send(t, "y")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "[+] Second")
	p.send(t, "q")
	p.finish(t)
}

func TestPickerNoColorWrappedReviewGate(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	v, err := newView(&tree{Version: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := v.model
	m.Panel(nativepicker.ReviewEdit, "Review", "Esc cancel", strings.Repeat("ab", 48)+"END", "Danger\x1b]payload\a")
	frame, err := m.Render(5, 24, v.color, 0)
	// Cursor positioning (e.g. CSI 1;1H) is required even without color.
	// Only SGR, with a final 'm', changes the presentation attributes.
	if err != nil || regexp.MustCompile("\x1b\\[[0-9;:]*m").Match(frame) {
		t.Fatal(string(frame), err)
	}
	if fx, _ := m.Step('y', 0); fx != nativepicker.Nothing {
		t.Fatal("unseen rows applied")
	}
	for range 4 {
		_, _ = m.Step(nativepicker.Down, 0)
		frame, err = m.Render(5, 24, v.color, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(string(frame), "END") || strings.Contains(string(frame), "\x1b]") || !strings.Contains(string(frame), `\x1b]payload\a`) {
		t.Fatal(string(frame))
	}
	if fx, err := m.Step('y', 0); err != nil || fx != nativepicker.ApplyReview {
		t.Fatal(fx, err)
	}
}
