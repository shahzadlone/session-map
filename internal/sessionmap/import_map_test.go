package sessionmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func importFixtureID(i int) string { return fmt.Sprintf("%032x", i) }

func writeImportFixture(t *testing.T, path string, entries []entry) {
	t.Helper()
	if err := save(path, tree{Version: 1, Entries: entries}); err != nil {
		t.Fatal(err)
	}
}

func importFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestImportMapLibraryReviewApplyReplay(t *testing.T) {
	s := sandbox(t)
	work := entry{ID: importFixtureID(1), Name: "Work", Kind: "group"}
	local := entry{ID: importFixtureID(2), Kind: "local", Name: "Private"}
	writeImportFixture(t, s.path, []entry{local, work})
	if err := s.saveBindings(map[string]binding{local.ID: {Dir: "/tmp", Argv: []string{"/bin/true"}}}); err != nil {
		t.Fatal(err)
	}
	before := importFileBytes(t, s.path)
	bindings := importFileBytes(t, s.bindingsPath())
	group := entry{ID: importFixtureID(3), Name: "Service/API", Parent: work.ID, Kind: "group"}
	var candidate []entry
	for i := range 50 {
		e := entry{ID: importFixtureID(4+i), Name: fmt.Sprintf("Repo %d", i), Parent: group.ID, Kind: "bay", Bay: fmt.Sprintf("repo-%d", i), Repo: fmt.Sprintf("https://example.org/repo-%d.git", i), Digest: fmt.Sprintf("%064x", i+1)}
		candidate = append(candidate, e)
	}
	// Parents need not precede children; the candidate must still include both.
	candidate = append(candidate, group, work)
	path := filepath.Join(t.TempDir(), "library.json")
	writeImportFixture(t, path, candidate)
	var out bytes.Buffer
	if err := s.importMap([]string{"--json", path}, &out); err != nil {
		t.Fatal(err)
	}
	var review importMapReview
	if err := json.Unmarshal(out.Bytes(), &review); err != nil {
		t.Fatal(err)
	}
	if len(review.Entries) != len(candidate) || !bytes.Equal(before, importFileBytes(t, s.path)) {
		t.Fatal("preview changed destination or omitted entries")
	}
	for i, row := range review.Entries {
		action := "add"
		if candidate[i] == work {
			action = "unchanged"
		}
		if row.entry != candidate[i] || row.Action != action {
			t.Fatalf("incomplete review %d: %+v", i, row)
		}
	}
	if err := s.importMap([]string{"--apply", path}, io.Discard); err == nil {
		t.Fatal("accepted unreviewed import")
	}
	if err := s.importMap([]string{"--apply", "--digest", review.Digest, path}, io.Discard); err != nil {
		t.Fatal(err)
	}
	tree, err := s.load()
	want := append([]entry{local, work}, candidate[:len(candidate)-1]...)
	if err != nil || !reflect.DeepEqual(tree.Entries, want) || !bytes.Equal(bindings, importFileBytes(t, s.bindingsPath())) {
		t.Fatalf("merge lost metadata, nesting, order, or local authority: %v", err)
	}
	st, err := os.Stat(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.applyImport(path, review.Digest); err == nil {
		t.Fatal("consumed digest still authorizes a different base map")
	}
	again, err := s.reviewImport(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range again.Entries {
		if row.Action != "unchanged" {
			t.Fatal("re-preview proposed changing an exact match")
		}
	}
	if _, err := s.applyImport(path, again.Digest); err != nil {
		t.Fatal(err)
	}
	now, err := os.Stat(s.path)
	if err != nil || !os.SameFile(st, now) {
		t.Fatalf("all-exact merge replaced destination: %v", err)
	}
}

func TestImportMapRejectWholeBatch(t *testing.T) {
	base := entry{ID: importFixtureID(1), Kind: "bay", Name: "Existing", Bay: "existing"}
	first := entry{ID: importFixtureID(2), Kind: "bay", Name: "First", Bay: "first"}
	for name, row := range map[string]entry{
		"retarget":         {ID: base.ID, Name: base.Name, Kind: "bay", Bay: "changed"},
		"metadata change":  {ID: base.ID, Name: base.Name, Kind: "bay", Bay: base.Bay, Repo: "https://example.org/x", Digest: strings.Repeat("a", 64)},
		"Bay ID collision": {ID: importFixtureID(3), Name: "Alias", Kind: "bay", Bay: base.Bay},
		"local":            {ID: importFixtureID(3), Name: "Office", Kind: "local"},
		"container":        {ID: importFixtureID(3), Name: "Box", Kind: "container"},
		"invalid repo":     {ID: importFixtureID(3), Name: "Creds", Kind: "bay", Bay: "b", Repo: "https://secret@example.org/work", Digest: strings.Repeat("0", 64)},
		"parent omitted":   {ID: importFixtureID(3), Parent: importFixtureID(4), Name: "Orphan", Kind: "group"},
	} {
		t.Run(name, func(t *testing.T) {
			s := sandbox(t)
			writeImportFixture(t, s.path, []entry{base, {ID: importFixtureID(4), Kind: "group", Name: "Base-only parent"}})
			original := importFileBytes(t, s.path)
			path := filepath.Join(t.TempDir(), "candidate.json")
			writeImportFixture(t, path, []entry{first})
			review, err := s.reviewImport(path)
			if err != nil {
				t.Fatal(err)
			}
			writeImportFixture(t, path, []entry{first, row})
			if _, err := s.reviewImport(path); err == nil {
				t.Fatal("partial import offered")
			}
			if _, err := s.applyImport(path, review.Digest); err == nil || !bytes.Equal(original, importFileBytes(t, s.path)) {
				t.Fatal("conflict mutated map")
			}
			if _, err := os.Lstat(s.private); !os.IsNotExist(err) {
				t.Fatalf("review created private state: %v", err)
			}
		})
	}
}

func TestImportMapPinRevalidatesCandidateAndPrivateState(t *testing.T) {
	for _, change := range []string{"candidate", "binding", "presenter", "peer", "unreadable bindings", "insecure state"} {
		t.Run(change, func(t *testing.T) {
			s := sandbox(t)
			path := filepath.Join(t.TempDir(), "lib.json")
			e := entry{ID: importFixtureID(1), Name: "Alpha", Kind: "bay", Bay: "alpha"}
			writeImportFixture(t, path, []entry{e})
			review, err := s.reviewImport(path)
			if err != nil {
				t.Fatal(err)
			}
			original := importFileBytes(t, s.path)
			if err := s.checkPrivate(true); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "candidate":
				e.Repo, e.Digest = "https://example.org/new.git", strings.Repeat("1", 64)
				writeImportFixture(t, path, []entry{e})
			case "binding":
				err = s.saveBindings(map[string]binding{e.ID: {Recipe: &recipeApproval{Bay: e.Bay, Path: "/tmp/recipe.json", Repo: "https://example.org/repo", Digest: strings.Repeat("2", 64)}}})
			case "presenter":
				err = os.Symlink("not-present", s.presenterPath(e.ID))
			case "peer":
				err = os.WriteFile(s.peerPinPath(e.ID), []byte("{}"), 0600)
			case "unreadable bindings":
				err = os.WriteFile(s.bindingsPath(), []byte("not json"), 0600)
			case "insecure state":
				err = os.Chmod(s.private, 0755)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.applyImport(path, review.Digest); err == nil || !bytes.Equal(original, importFileBytes(t, s.path)) {
				t.Fatal("apply ignored changed candidate or unsafe private state")
			}
		})
	}
}

func TestImportMapRacingPreviews(t *testing.T) {
	s := sandbox(t)
	paths := [2]string{}
	reviews := [2]importMapReview{}
	for i := range paths {
		paths[i] = filepath.Join(t.TempDir(), "candidate.json")
		writeImportFixture(t, paths[i], []entry{{ID: importFixtureID(i + 1), Name: "G", Kind: "group"}})
		var err error
		reviews[i], err = s.reviewImport(paths[i])
		if err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var errs [2]error
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.applyImport(paths[i], reviews[i].Digest)
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("expected only one transaction on this base: %v", errs)
	}
	tree, err := s.load()
	if err != nil || len(tree.Entries) != 1 {
		t.Fatalf("invalid final map: %v", err)
	}
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	if tree.Entries[0] != reviews[winner].Entries[0].entry {
		t.Fatal("losing proposal changed published map")
	}
}
