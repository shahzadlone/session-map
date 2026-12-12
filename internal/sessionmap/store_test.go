package sessionmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"strings"
	"testing"
)

func sandbox(t *testing.T) store {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	s, err := locations(filepath.Join(dir, "maps", "map.json"))
	if err != nil {
		t.Fatal(err)
	}
	run(t, s, "init")
	return s
}
func run(t *testing.T, s store, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := s.command(args[0], args[1:], &buf); err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	return strings.TrimSpace(buf.String())
}
func deny(t *testing.T, s store, args ...string) {
	t.Helper()
	var buf bytes.Buffer
	if err := s.command(args[0], args[1:], &buf); err == nil {
		t.Fatalf("accepted %q", args)
	}
}
func TestTreeDepthAndEntryLimits(t *testing.T) {
	// Leaves precede their parents, and all 9,936 leaves share the deepest
	// group. File order must not affect index construction or the depth cap.
	const groups = 64
	var tr tree
	tr.Version = 1
	tr.Entries = make([]entry, 10000)
	groupID := func(i int) string { return fmt.Sprintf("%032x", i+1) }
	deepest := groupID(9999)
	for i := range tr.Entries {
		tr.Entries[i] = entry{ID: groupID(i), Name: "leaf", Kind: "local", Parent: deepest}
	}
	for i := 10000 - groups; i < 10000; i++ {
		e := &tr.Entries[i]
		e.Kind = "group"
		e.Parent = ""
		if i > 10000-groups {
			e.Parent = groupID(i - 1)
		}
	}
	if err := tr.validate(); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 9999} {
		if got := tr.index(groupID(i)); got != i {
			t.Fatalf("index %d: %d", i, got)
		}
	}
	if tr.index(groupID(10000)) != -1 {
		t.Fatal("absent entry acquired an index")
	}
	tr.Entries = append(tr.Entries, entry{ID: groupID(10000), Name: "extra", Kind: "local"})
	if err := tr.validate(); err == nil {
		t.Fatal("accepted 10,001 entries")
	}
	tr.Entries = tr.Entries[:10000]
	tr.Entries[0].Kind = "group"
	tr.Entries[1].Parent = tr.Entries[0].ID
	if err := tr.validate(); err == nil || !strings.Contains(err.Error(), "64 nested groups") {
		t.Fatalf("accepted or misdiagnosed 65 parents: %v", err)
	}
	tr.Entries[0].Parent = tr.Entries[0].ID
	if err := tr.validate(); err == nil {
		t.Fatal("accepted self-parent cycle")
	}
}

func TestTreeRejectsMalformedPortableFields(t *testing.T) {
	const route = "https://example.org/repo"
	id := strings.Repeat("a", 32)
	group := entry{ID: id, Name: "A", Kind: "group"}
	for _, tc := range []struct {
		row    entry
		reason string
	}{
		{entry{ID: strings.ToUpper(id), Name: "a", Kind: "local"}, "entry ID or name"},
		{entry{ID: id, Name: "\x1b", Kind: "bay", Bay: "work"}, "entry ID or name"},
		{entry{ID: id, Name: "a", Kind: "unknown"}, "unknown kind"},
		{entry{ID: id, Name: "a", Kind: "container", Repo: route}, "belong only on Bay"},
		{entry{ID: id, Name: "a", Kind: "bay", Bay: strings.Repeat("x", 65)}, "Bay ID"},
		{entry{ID: id, Name: "a", Kind: "bay", Bay: "work", Repo: route}, "portable recipe"},
		{entry{ID: id, Name: "a", Kind: "bay", Bay: "work", Digest: strings.Repeat("b", 64)}, "portable recipe"},
		{entry{ID: id, Name: "a", Kind: "bay", Bay: "work", Repo: route, Digest: strings.Repeat("B", 64)}, "portable recipe"},
		{entry{ID: id, Name: "a", Kind: "local", Parent: id}, "missing group parent"},
		{entry{ID: id, Name: "a", Kind: "group", Parent: "absent"}, "missing group parent"},
	} {
		tr := tree{Version: 1, Entries: []entry{tc.row}}
		if err := tr.validate(); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%+v: wanted %q, got %v", tc.row, tc.reason, err)
		}
	}
	tr := tree{Version: 1, Entries: []entry{group, group}}
	if err := tr.validate(); err == nil || !strings.Contains(err.Error(), "duplicate entry") {
		t.Fatalf("duplicate ID: %v", err)
	}
}

func TestBindingIdentityAndRevocation(t *testing.T) {
	s := sandbox(t)
	g := run(t, s, "add", "group", "one")
	id := run(t, s, "add", "local", "computer")
	dir := t.TempDir()
	run(t, s, "bind", id, dir, "--", "/bin/echo", "a; touch injected")
	run(t, s, "rename", id, "new name")
	run(t, s, "reparent", id, g)
	var listed []struct{ ID, Name, Status string }
	if err := json.Unmarshal([]byte(run(t, s, "list", "--json")), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[1].ID != id || listed[1].Name != "new name" || listed[1].Status != "LOCAL UNCONFINED" {
		t.Fatal(listed)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(dir)) || bytes.Contains(data, []byte("echo")) {
		t.Fatal("portable map exposed binding")
	}
	copyMap := store{filepath.Join(filepath.Dir(s.path), "copy.json"), s.private}
	if err = os.WriteFile(copyMap.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if run(t, copyMap, "bindings") != "{}" {
		t.Fatal("copied map inherited authority")
	}
	entries, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	e := entries.Entries[entries.index(id)]
	old, err := s.bindings()
	if err != nil {
		t.Fatal(err)
	}
	// If the revocation check regresses, the test must fail, not exec over itself.
	old[id] = binding{Dir: dir, Argv: []string{filepath.Join(dir, "missing-program")}}
	run(t, s, "unbind", id)
	if err = s.openSelection(e, old); err == nil || !strings.Contains(err.Error(), "authorization changed") {
		t.Fatalf("stale launch: %v", err)
	}
	deny(t, s, "open", id)
	run(t, s, "bind", id, dir, "--", "/bin/echo")
	run(t, s, "remove", id)
	if run(t, s, "bindings") != "{}" {
		t.Fatal("removed entry retained authority")
	}
}
func TestInvalidEditsLeaveMapUnchanged(t *testing.T) {
	s := sandbox(t)
	a := run(t, s, "add", "group", "A")
	b := run(t, s, "add", "--parent", a, "group", "B")
	c := run(t, s, "add", "bay", "API", "api")
	before, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	deny(t, s, "reparent", a, b)
	deny(t, s, "remove", a)
	deny(t, s, "reparent", a, c)
	deny(t, s, "add", "bay", "duplicate", "api")
	deny(t, s, "rename", c, "bad\x1b[2J")
	deny(t, s, "add", "bay", "Bad", "--help")
	deny(t, s, "bind", c, t.TempDir(), "--", "/bin/echo")
	after, err := os.ReadFile(s.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rejected edit changed map", err)
	}
	// A valid ID and map path do not grant permission to override a local command.
	if err = os.WriteFile(s.path, bytes.Replace(before, []byte(`"name": "A"`), []byte(`"argv":["/bin/sh"], "name": "A"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	deny(t, s, "list")
}
func TestFolderImportIsPreviewFirst(t *testing.T) {
	s := sandbox(t)
	dir := t.TempDir()
	for _, name := range []string{"zeta", "alpha", ".secret"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "zeta"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if got := run(t, s, "import-folders", dir); got != `["alpha","zeta"]` {
		t.Fatal(got)
	}
	if got := run(t, s, "list", "--json"); got != "[]" {
		t.Fatal(got)
	}
	ids := strings.Fields(run(t, s, "import-folders", "--apply", dir))
	if len(ids) != 2 {
		t.Fatal(ids)
	}
	if got := run(t, s, "import-folders", dir); got != "[]" {
		t.Fatal(got)
	}
	for _, id := range ids {
		deny(t, s, "open", id)
	}
	if got := run(t, s, "bindings"); got != "{}" {
		t.Fatal(got)
	}
}

func TestRetargetPreservesIDWithoutResurrectingLocalApproval(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "Service")
	run(t, s, "bind", id, t.TempDir(), "--", "/bin/echo")
	deny(t, s, "retarget", id, "bay", "--invalid")
	if run(t, s, "bindings") == "{}" {
		t.Fatal("rejected edit revoked binding")
	}
	run(t, s, "retarget", id, "bay", "service")
	tr, err := s.load()
	if err != nil || tr.Entries[0].ID != id || tr.Entries[0].Bay != "service" {
		t.Fatal(tr, err)
	}
	run(t, s, "retarget", id, "local")
	if run(t, s, "bindings") != "{}" {
		t.Fatal("stale local launch survived migration")
	}
	deny(t, s, "open", id)
}
