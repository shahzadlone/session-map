package nativepicker

import (
	"bytes"
	"testing"
)

func TestPagedLibraryReviewRejectsPastedApproval(t *testing.T) {
	m := New(0)
	if err := m.Build(); err != nil {
		t.Fatal(err)
	}
	m.Panel(ReviewEdit, "Import digest", "Esc back / y apply", "one", "two", "three", "four", "five", "six")
	if _, err := m.Render(5, 32, false, Nothing); err != nil {
		t.Fatal(err)
	}
	var decoder Decoder
	push := func(input string) Effect {
		t.Helper()
		var result Effect
		for _, b := range []byte(input) {
			k, err := decoder.Push(int(b))
			if err != nil {
				t.Fatal(err)
			}
			if k == 0 {
				continue
			}
			result, err = m.Step(k, 0)
			if err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	if fx := push("y"); fx != Nothing {
		t.Fatal("unseen changes approved", fx)
	}
	push("\x1b[6~")
	frame, err := m.Render(5, 32, false, Nothing)
	if err != nil || !bytes.Contains(frame, []byte("six")) {
		t.Fatal("page down did not reveal final row", string(frame), err)
	}
	if fx := push("\x1b[200~y\r\x1b[201~\r"); fx != Nothing || m.Mode() != ReviewEdit {
		t.Fatal("paste or Enter approved", fx)
	}
	push("\x1b[5~")
	frame, err = m.Render(5, 32, false, Nothing)
	if err != nil || !bytes.Contains(frame, []byte("one")) || push("y") != Nothing {
		t.Fatal("approval gate stale after paging up", string(frame), err)
	}
	push("\x1b[6~")
	if _, err := m.Render(5, 32, false, Nothing); err != nil {
		t.Fatal(err)
	}
	if fx := push("y"); fx != ApplyReview {
		t.Fatal("final explicit y refused", fx)
	}
}
