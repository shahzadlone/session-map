package sessionmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise Bay's actual list reader for 50 private disposable registrations.
// No images, daemon, checkouts or guest processes are required for this test.
func TestImportMapEnrolledBayLibrary(t *testing.T) {
	bay := os.Getenv("SESSION_MAP_TEST_BAY")
	if bay == "" {
		t.Skip("set SESSION_MAP_TEST_BAY to an absolute trusted Bay executable")
	}
	if !filepath.IsAbs(bay) {
		t.Fatal("SESSION_MAP_TEST_BAY must be absolute")
	}
	s := sandbox(t)
	root := filepath.Join(t.TempDir(), "bay")
	t.Setenv("BAY_HOME", root)
	t.Setenv("SESSION_MAP_BAY", bay)
	t.Setenv("BAY_MSB", filepath.Join(t.TempDir(), "no-runtime"))
	b, err := exec.Command(bay, "init").Output()
	if err != nil {
		t.Fatal(err)
	}
	owner := strings.TrimSpace(string(b))
	writeProject := func(i int, phase string) {
		t.Helper()
		id := fmt.Sprintf("service-%02d", i)
		raw, err := json.Marshal(map[string]any{"id": id, "version": 1, "owner": owner, "generation": 1, "phase": phase, "vm": "bay-" + id,
			"image": strings.Repeat("c", 64), "memory_mib": 256, "cpus": 1, "network": "off",
			"entry": []string{"guest-program", "private-arg"}, "binding": "/private-host-folder", "repo": "/private-bundle.git"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "projects", id+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 50 {
		writeProject(i, "stopped")
	}
	group := entry{ID: importFixtureID(1), Name: "Fleet", Kind: "group"}
	prior := entry{ID: importFixtureID(2), Name: "Do not rename or move", Kind: "bay", Bay: "service-21", Order: 1,
		Repo: "https://example.org/service.git", Digest: strings.Repeat("b", 64)}
	writeImportFixture(t, s.path, []entry{group, prior})
	before := importFileBytes(t, s.path)
	var out bytes.Buffer
	if err := s.importMap([]string{"--from-bay", "--parent", group.ID, "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var review importMapReview
	if err := json.Unmarshal(out.Bytes(), &review); err != nil {
		t.Fatal(err)
	}
	if len(review.Entries) != 50 || strings.Contains(out.String(), "private-") || !bytes.Equal(before, importFileBytes(t, s.path)) {
		t.Fatal("incomplete, unredacted or mutating registry review")
	}
	for i, row := range review.Entries {
		if row.Bay == prior.Bay {
			if row.Action != "unchanged" || row.entry != prior {
				t.Fatal("existing Bay identity would be reassigned")
			}
			continue
		}
		id := fmt.Sprintf("service-%02d", i)
		if row.Action != "add" || !validEntryID(row.ID) || row.entry != (entry{ID: row.ID, Parent: group.ID, Kind: "bay", Bay: id, Name: id}) {
			t.Fatalf("unexpected proposed enrolled mapping: %+v", row)
		}
	}
	writeProject(50, "creating")
	if _, err := s.applyBayImport(group.ID, review.Digest); err == nil || !bytes.Equal(before, importFileBytes(t, s.path)) {
		t.Fatal("registry membership changed without requiring a new review")
	}
	if err := os.Remove(filepath.Join(root, "projects", "service-50.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.applyBayImport("", review.Digest); err == nil {
		t.Fatal("different parent accepted reviewed digest")
	}
	writeProject(1, "running") // A phase change cannot become a mapping change.
	if err := s.importMap([]string{"--from-bay", "--parent", group.ID, "--apply", "--digest", review.Digest}, io.Discard); err != nil {
		t.Fatal(err)
	}
	final, err := s.load()
	if err != nil || len(final.Entries) != 51 || final.Entries[0] != group || final.Entries[1] != prior {
		t.Fatalf("wrong merged library: %v", err)
	}
	for _, row := range review.Entries {
		i := final.index(row.ID)
		if i < 0 || final.Entries[i] != row.entry {
			t.Fatal("applied entry differs from reviewed route", row.Bay)
		}
	}
	if _, err := os.Stat(s.private); !os.IsNotExist(err) {
		t.Fatal("registry import created private authority", err)
	}
}

func TestImportMapRejectsUnavailableOrMalformedBay(t *testing.T) {
	s := sandbox(t)
	root := filepath.Join(t.TempDir(), "bay")
	bin := filepath.Join(t.TempDir(), "bay-list")
	log := filepath.Join(t.TempDir(), "invocations")
	t.Setenv("BAY_HOME", root)
	t.Setenv("SESSION_MAP_BAY", bin)
	t.Setenv("IMPORT_LOG", log)
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$IMPORT_LOG"
[ "$#" = 2 ] && [ "$1" = list ] && [ "$2" = --json ] || exit 2
[ "$IMPORT_LIST" != failure ] || exit 3
printf '%s\n' "$IMPORT_LIST"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reviewBayImport(""); err == nil {
		t.Fatal("missing Bay registry accepted")
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("invoked Bay without first checking registry existence")
	}
	for _, d := range []string{"projects", "images", "locks"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	owner := strings.Repeat("1", 32)
	if err := os.WriteFile(filepath.Join(root, "owner"), []byte(owner+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reviewBayImport(importFixtureID(2)); err == nil {
		t.Fatal("unknown parent accepted")
	}
	row := `{"id":"app","owner":"` + owner + `","generation":1,"phase":"stopped","version":1}`
	t.Setenv("IMPORT_LIST", "["+row+"]")
	review, err := s.reviewBayImport("")
	if err != nil {
		t.Fatal(err)
	}
	before := importFileBytes(t, s.path)
	cases := []string{"null", "{", "failure", `[{}]`, "[" + row + "," + row + "]", "[" + strings.Replace(row, "stopped", "unknown", 1) + "]"}
	for _, bad := range cases {
		t.Setenv("IMPORT_LIST", bad)
		if _, err := s.applyBayImport("", review.Digest); err == nil || !bytes.Equal(before, importFileBytes(t, s.path)) {
			t.Fatalf("failed list admitted: %q", bad)
		}
	}
	t.Setenv("IMPORT_LIST", "["+row+"]")
	if err := s.saveBindings(map[string]binding{review.Entries[0].ID: {Dir: "/tmp", Argv: []string{"/bin/true"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.applyBayImport("", review.Digest); err == nil || !bytes.Equal(before, importFileBytes(t, s.path)) {
		t.Fatal("newly generated identity inherited orphaned authority")
	}
	occupied := entry{ID: review.Entries[0].ID, Name: "Existing group", Kind: "group"}
	writeImportFixture(t, s.path, []entry{occupied})
	previous := importFileBytes(t, s.path)
	if _, err := s.reviewBayImport(""); err == nil || !bytes.Equal(previous, importFileBytes(t, s.path)) {
		t.Fatal("registry ignored generated ID collision with a different map identity")
	}
	got := importFileBytes(t, log)
	if string(got) != strings.Repeat("list --json\n", len(cases)+3) {
		t.Fatalf("unexpected queries: %q", got)
	}
}
