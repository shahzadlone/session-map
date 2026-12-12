package nativepicker

import (
	"slices"
	"testing"
)

func TestKeysDiscardPasteAndControlStrings(t *testing.T) {
	var d Decoder
	var got []rune
	for _, b := range []byte("\x1b[200~q\r\x1b[A\x1b[201~\x1b]0;q\r\x07\x1bOA\x1b[Bé") {
		k, err := d.Push(int(b))
		if err != nil {
			t.Fatal(err)
		}
		if k != 0 {
			got = append(got, k)
		}
	}
	if !slices.Equal(got, []rune{Up, Down, 'é'}) {
		t.Fatal(got)
	}
}

func TestTimeoutNeverReleasesPartialSequence(t *testing.T) {
	var d Decoder
	push := func(c int) rune {
		t.Helper()
		r, err := d.Push(c)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if push(27) != 0 || !d.WaitingEscape() || push(Timeout) != Escape || d.WaitingEscape() {
		t.Fatal("lone Escape timeout")
	}
	var got []rune
	for _, b := range []byte("\x1b[C\x1bPq\r\x1b\\\x1b[200~\x03yn\x1b[201~\xed\xa0\x80\xf4\x90\x80\x80界🦉") {
		if r := push(int(b)); r != 0 {
			got = append(got, r)
		}
		if !d.WaitingEscape() && push(Timeout) != 0 {
			t.Fatal("partial key emitted on timeout")
		}
	}
	if !slices.Equal(got, []rune{Right, '界', '🦉'}) {
		t.Fatal(got)
	}
}
