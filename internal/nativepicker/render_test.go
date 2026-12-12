package nativepicker

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRenderSelectedWideScalarAtRightEdge(t *testing.T) {
	m := New(2)
	m.SetNode(0, 0, "Work", "")
	m.SetNode(1, 1, "界界", "")
	if err := m.Build(); err != nil {
		t.Fatal(err)
	}
	m.Observe(0, Group, "root", "", "")
	m.Observe(1, Local|Bound, "child", "", "")
	if err := m.ExpandAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Step(Down, Group); err != nil {
		t.Fatal(err)
	}
	for _, color := range []bool{false, true} {
		frame, err := m.Render(8, 26, color, Nothing)
		if err != nil {
			t.Fatal(err)
		}
		selected := ">   [LOCAL UNCONFINED] 界"
		begin, end := "\x1b[3;1H", "\x1b[7;1H"
		if color {
			begin += "\x1b[7m"
			end = "\x1b[0m" + end
		} else if bytes.Contains(frame, []byte("\x1b[0m")) || bytes.Contains(frame, []byte("\x1b[7m")) {
			t.Fatalf("NO_COLOR leaked SGR: %q", frame)
		}
		if !utf8.Valid(frame) || !bytes.Contains(frame, []byte(begin+selected+end+"ID child")) {
			t.Fatalf("clipping or selection leaked across rows: %q", frame)
		}
	}
}

func TestRenderPreviewWrappingAndLargeFrame(t *testing.T) {
	m := New(0)
	if err := m.Build(); err != nil {
		t.Fatal(err)
	}
	m.SetMode(Preview)
	m.SetFields("X", "LOCAL", "refuse", "alpha\u2005bravo\u0085charlie delta echo", "map", "12:00:00 UTC")
	frame, err := m.Render(7, 25, false, Nothing)
	if err != nil || !bytes.Contains(frame, []byte("\x1b[3;1Halpha bravo charlie\x1b[4;1Hdelta echo")) {
		t.Fatalf("wrapped preview: %q, %v", frame, err)
	}
	word := strings.Repeat("w", 8100)
	m.SetFields("X", "LOCAL", "refuse", word, "map", "12:00:00 UTC")
	frame, err = m.Render(5, 8200, false, Nothing)
	if err != nil || !bytes.Contains(frame, []byte(word+"\x1b[4;1HSource: map")) || !bytes.HasSuffix(frame, []byte("Nothing launched")) {
		t.Fatalf("truncated large preview (%d bytes): %v", len(frame), err)
	}
}
