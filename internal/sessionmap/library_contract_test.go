package sessionmap

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A Bay protocol recorder still represents an initialized registry. Read-only
// UI tests must not rely on Bay creating one as an incidental effect of list.
func fixtureBayRegistry(t *testing.T, ids ...string) string {
	t.Helper()
	root := t.TempDir()
	profileRuntimeFixture(t, root)
	for _, d := range []string{"projects", "images", "locks"} {
		if err := os.Mkdir(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "owner"), []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := os.WriteFile(filepath.Join(root, "locks", id+".lock"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSiblingRankPreservesIdentityAndPortableOrder(t *testing.T) {
	s := sandbox(t)
	group := run(t, s, "add", "group", "work")
	z := run(t, s, "add", "--parent", group, "local", "Z")
	a := run(t, s, "add", "--parent", group, "local", "A")
	m := run(t, s, "add", "--parent", group, "local", "M")
	run(t, s, "bind", z, t.TempDir(), "--", "/bin/true")
	check := func(want ...string) {
		t.Helper()
		var rows []entry
		if err := json.Unmarshal([]byte(run(t, s, "list", "--json")), &rows); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range rows {
			got = append(got, e.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("order %q; want %q", got, want)
		}
	}
	check(group, a, m, z)
	run(t, s, "order", z, "65535")
	check(group, z, a, m)
	run(t, s, "order", m, "1")
	check(group, m, z, a)
	run(t, s, "order", a, "1")
	check(group, a, m, z)
	for _, v := range []string{"0", "65536", "-1", "", "1.5"} {
		deny(t, s, "order", z, v)
	}
	check(group, a, m, z)
	run(t, s, "order", m, "auto")
	check(group, a, z, m)
	if b, err := s.bindings(); err != nil || !b[z].local() {
		t.Fatalf("lost binding under portable rank: %v", err)
	}
}
func TestJournalPublisherRefusesSubstitution(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "native.jsonl")
	write := func(f *os.File) error { _, err := f.WriteString("selected bytes"); return err }
	if err := publishJournal(dest, write); err != nil {
		t.Fatal(err)
	}
	if err := publishJournal(dest, func(f *os.File) error { _, e := f.WriteString("replacement"); return e }); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || !bytes.Equal(b, []byte("selected bytes")) {
		t.Fatal(string(b), err)
	}
	link := filepath.Join(dir, "alias")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if f, err := openJournalFile(filepath.Join(link, "native.jsonl")); err == nil {
		f.Close()
		t.Fatal("followed incoming directory symlink")
	}
	if err := publishJournal(filepath.Join(link, "new"), write); err == nil {
		t.Fatal("followed destination symlink")
	}
	broken := filepath.Join(dir, "partial")
	want := errors.New("incomplete transfer")
	if err := publishJournal(broken, func(f *os.File) error { f.WriteString("partial"); return want }); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(broken); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("published failed import", err)
	}
}
func TestExactHarnessRouteIsPrivateAndHonorsTransferLease(t *testing.T) {
	s := sandbox(t)
	cwd := t.TempDir()
	older := filepath.Join(t.TempDir(), "chosen.jsonl")
	piWrite(t, older, piFixture(cwd, piID))
	t.Setenv("SESSION_MAP_PI", "/bin/echo")
	entry := run(t, s, "add", "local", "Notebook")
	deny(t, s, "harness", "pi", "bind", entry, t.TempDir(), older)
	run(t, s, "harness", "pi", "bind", entry, cwd, older)
	// The selected map is public routing metadata, never the authority file.
	raw, err := os.ReadFile(s.path)
	if err != nil || bytes.Contains(raw, []byte(piID)) || bytes.Contains(raw, []byte(older)) {
		t.Fatal("journal identity escaped into map", err)
	}
	b, err := s.bindings()
	if err != nil || b[entry].HarnessID != piID {
		t.Fatal("exact bind missing", err)
	}
	lease, err := s.harnessLease("pi", piID)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	cmd := exec.Command(os.Args[0], "--map", s.path, "open", entry)
	cmd.Env = append(os.Environ(), "SESSION_MAP_PANE_TEST=run", "XDG_STATE_HOME="+filepath.Dir(s.private))
	if text, e := cmd.CombinedOutput(); e == nil || !strings.Contains(string(text), errThreadBusy.Error()) {
		t.Fatalf("expected writer exclusion, got %v: %s", e, text)
	}
	lease.Close()
	if err := os.Rename(older, older+".old"); err != nil {
		t.Fatal(err)
	}
	piWrite(t, older, piFixture(cwd, piID))
	if p := run(t, s, "plan", entry, "--json"); !strings.Contains(p, `"action":"refuse"`) {
		t.Fatal("same UUID in a replacement file passed approved identity", p)
	}
	run(t, s, "unbind", entry)
	if p := run(t, s, "plan", entry, "--json"); !strings.Contains(p, `"action":"refuse"`) {
		t.Fatal("revoked session still launchable", p)
	}
}

func TestHarnessWitnessPermitsAppendNotReplacement(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "selected.jsonl")
	if err := os.WriteFile(p, []byte("header\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := witnessJournal("/bin/true", p, -1)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("more\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	v, err := witnessJournal("/bin/true", p, w.PrefixBytes)
	if err != nil || v != w {
		t.Fatal("append lost identity", err)
	}
	if err := os.WriteFile(p, []byte("other!\n"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err = witnessJournal("/bin/true", p, w.PrefixBytes)
	if err != nil || v == w {
		t.Fatal("rewritten prefix retained identity", err)
	}
	other := filepath.Join(dir, "copy")
	if err := os.WriteFile(other, []byte("header\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, p); err != nil {
		t.Fatal(err)
	}
	v, err = witnessJournal("/bin/true", p, w.PrefixBytes)
	if err != nil || v == w {
		t.Fatal("replaced inode retained identity", err)
	}
}
