package nativepersistence

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestNoReplaceRace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	type attempt struct {
		name string
		err  error
	}
	start := make(chan struct{})
	const names = "abcdefgh"
	results := make(chan attempt, len(names))
	for _, id := range names {
		go func(name string) {
			<-start
			results <- attempt{name, Publish(path, name, true, false)}
		}(string(id))
	}
	close(start)
	winner := ""
	for range len(names) {
		r := <-results
		switch {
		case errors.Is(r.err, os.ErrExist):
		case r.err != nil:
			t.Error(r.err)
		case winner != "":
			t.Errorf("two successful initializations: %q, %q", winner, r.name)
		default:
			winner = r.name
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || winner == "" || string(got) != "\""+winner+"\"\n" {
		t.Fatalf("winner %q, installed bytes %q, error %v", winner, got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "map.json" {
		t.Fatalf("staging names survived installation: %v, %v", entries, err)
	}
}

func TestReplacementAndBoundedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	// Quotes and a newline count against the size limit. Replacement must
	// overwrite the symlink itself, not open its target for writing.
	payload := strings.Repeat("x", MaxBytes-3)
	if err := Publish(path, payload, false, false); err != nil {
		t.Fatal(err)
	}
	if err := Publish(path, payload+"x", false, false); err == nil {
		t.Fatal("published more than the wire-size limit")
	}
	var value string
	if err := ReadJSON(path, &value, false); err != nil || value != payload {
		t.Fatalf("boundary-size document lost: length %d, err %v", len(value), err)
	}
	if data, err := os.ReadFile(other); err != nil || string(data) != "unrelated" {
		t.Fatalf("changed symlink target: %q, %v", data, err)
	}
	// This extra byte is valid trailing JSON whitespace, so only the byte
	// limit (not the decoder) can reject this otherwise valid document.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(" "); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(path, &value, false); err == nil {
		t.Fatal("accepted oversized on-disk document")
	}
}

func TestPrivateDocumentSafety(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	path := filepath.Join(state, "bindings.json")
	// Passive reads don't create either the directory or the document.
	var doc struct{ Count int }
	if err := ReadJSON(path, &doc, true); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := Publish(path, struct{ Count int }{42}, false, true); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(path, &doc, true); err != nil || doc.Count != 42 {
		t.Fatal(doc, err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(path, &doc, true); err == nil {
		t.Fatal("accepted group-readable private document")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(state, 0755); err != nil {
		t.Fatal(err)
	}
	disallow := func(p string) {
		t.Helper()
		if err := ReadJSON(p, &doc, true); err == nil {
			t.Fatal("read from unsafe parent", p)
		}
		if err := Publish(p, nil, false, true); err == nil {
			t.Fatal("published to unsafe parent", p)
		}
		if err := RemovePrivate(p); err == nil {
			t.Fatal("removed from unsafe parent", p)
		}
	}
	disallow(path)
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	redirect := filepath.Join(dir, "redirect")
	if err := os.Symlink(state, redirect); err != nil {
		t.Fatal(err)
	}
	disallow(filepath.Join(redirect, "bindings.json"))
	if err := CheckDirectory(redirect+"/", true); err == nil {
		t.Fatal("accepted symlink masquerading as a private directory")
	}
	link := filepath.Join(state, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, private := range []bool{false, true} {
		if err := ReadJSON(link, &doc, private); err == nil {
			t.Fatal("followed document symlink")
		}
	}
	if err := RemovePrivate(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("did not remove link: %v", err)
	}
	if err := ReadJSON(path, &doc, true); err != nil || doc.Count != 42 {
		t.Fatalf("altered protected document: %v, %v", doc, err)
	}
}

func TestProtectedJSONRefusals(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "document")
	var doc struct{ Name string }
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	// Keep both FIFO ends open so even regression to a blocking open won't
	// hang the test of non-regular-file rejection.
	hold, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	if _, err := hold.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(path, &doc, false); err == nil {
		t.Fatal("read FIFO as portable JSON")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{
		[]byte(`{"Unexpected":true}`), []byte(`{"Name":"x"} {}`),
		[]byte("{\"Name\":\"\xff\"}"),
	} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if err := ReadJSON(path, &doc, false); err == nil {
			t.Fatalf("accepted invalid input %q", bad)
		}
	}
}
