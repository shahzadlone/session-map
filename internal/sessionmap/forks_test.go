package sessionmap

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForkMapKeepsOnlyRestoredRoutes(t *testing.T) {
	s := sandbox(t)
	work := run(t, s, "add", "group", "Work")
	db := run(t, s, "add", "--parent", work, "group", "Databases")
	leaf := run(t, s, "add", "--parent", db, "bay", "Defra", "defra")
	run(t, s, "recipe", "--repo", "https://example.org/defra.git", "--digest", strings.Repeat("a", 64), leaf)
	local := run(t, s, "add", "--parent", db, "local", "legacy")
	run(t, s, "bind", local, t.TempDir(), "--", "/bin/echo", "private host command")
	run(t, s, "add", "bay", "Other host", "elsewhere")
	before, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "inventory.json")
	if err := os.WriteFile(path, []byte(`{"kind":"backup","projects":["defra","not-on-map"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	result := run(t, s, "fork-map", "--prefix", "recovered-", path)
	var fork tree
	if err := json.Unmarshal([]byte(result), &fork); err != nil {
		t.Fatal(err)
	}
	want := entry{ID: leaf, Parent: db, Name: "Defra", Kind: "bay", Bay: "recovered-defra"}
	if fork.validate() != nil || len(fork.Entries) != 3 || fork.Entries[0].ID != work || fork.Entries[1].Parent != work || fork.Entries[2] != want {
		t.Fatal(result)
	}
	after, err := os.ReadFile(s.path)
	if err != nil || !bytes.Equal(before, after) || !strings.Contains(run(t, s, "bindings"), "private host command") {
		t.Fatal("source map or binding changed", err)
	}
	for _, inv := range []string{
		`{"kind":"move","projects":["defra"],"destination_owner":"test"}`,
		`{"kind":"backup","projects":["else"]}`,
		`{"kind":"backup","projects":["defra","defra"]}`,
		`{"kind":"backup","projects":["defra","recovered-defra"]}`,
		`{"kind":"backup","projects":["defra","elsewhere-1","recovered-elsewhere-1"]}`,
		`{"kind":"backup","projects":["defra","` + strings.Repeat("x", 55) + `"]}`,
		`{"kind":"backup","projects":["defra","../unsafe"]}`,
	} {
		if err := os.WriteFile(path, []byte(inv), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := s.command("fork-map", []string{"--prefix", "recovered-", path}, &out); err == nil || out.Len() != 0 {
			t.Fatalf("accepted or emitted partial map: %s", inv)
		}
	}
}
