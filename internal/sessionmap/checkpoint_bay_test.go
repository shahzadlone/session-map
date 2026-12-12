package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Optional real-backend integration. No existing controller state, sandbox
// daemon, network, or guest needed. Bay reads its own journals and receipts.
func TestCheckpointBayJournal(t *testing.T) {
	bay := os.Getenv("SESSION_MAP_TEST_BAY")
	if bay == "" {
		t.Skip("set SESSION_MAP_TEST_BAY to an absolute trusted Bay executable")
	}
	if !filepath.IsAbs(bay) {
		t.Fatal("SESSION_MAP_TEST_BAY must be absolute")
	}
	s, id, root := checkpointFixture(t)
	t.Setenv("SESSION_MAP_BAY", bay)
	t.Setenv("BAY_MSB", filepath.Join(t.TempDir(), "no-runtime"))
	put := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	putJSON := func(name string, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		put(name, raw)
	}
	owner := strings.Repeat("f", 32)
	put("owner", []byte(owner+"\n"))
	putJSON("projects/db.json", map[string]any{"version": 1, "owner": owner, "generation": 1, "id": "db", "vm": "bay-fixture", "phase": "stopped", "image": strings.Repeat("c", 64), "network": "off", "memory_mib": 256, "cpus": 1})
	manifest := func() map[string][32]byte {
		t.Helper()
		files := make(map[string][32]byte)
		err := filepath.WalkDir(root, func(p string, ent fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ent.IsDir() {
				files[p] = [32]byte{}
				return nil
			}
			raw, err := os.ReadFile(p)
			files[p] = sha256.Sum256(raw)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	inspect := func() CheckpointStatus {
		t.Helper()
		before := manifest()
		c, err := s.checkpointStatus(entry{ID: id, Kind: "bay", Bay: "db"})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, manifest()) {
			t.Fatal("status changed the stopped controller's registry, locks or workflows")
		}
		return c
	}
	if c := inspect(); c.Publication != "never-captured" || c.Sequence != 0 {
		t.Fatalf("empty controller reported a capture: %+v", c)
	}
	const dir = "workflows/checkpoints/db/"
	if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
		t.Fatal(err)
	}
	const url = "https://private.invalid/project.git"
	const ref = "refs/heads/bay-wip/db/checkpoint-0000000000000002-0123456789abcdef01234567"
	const previous = "refs/heads/bay-wip/db/checkpoint-0000000000000001-123456789abcdef012345678"
	bundle := strings.Repeat("d", 64)
	putJSON(dir+"autosave.json", map[string]any{"sequence": 2, "bundle_sha256": bundle, "publication": "not-attempted", "url": url, "ref": ref,
		"fingerprint":    map[string]string{"parent_head": strings.Repeat("1", 40), "worktree": strings.Repeat("2", 40)},
		"last_confirmed": map[string]string{"status": "confirmed", "url": url, "ref": previous, "bundle_sha256": strings.Repeat("b", 64)}})
	journal := dir + fmt.Sprintf("push-%x.json", sha256.Sum256([]byte(ref)))
	for _, publication := range []string{"attempted-unconfirmed", "confirmed"} {
		putJSON(journal, map[string]string{"bundle_sha256": bundle, "status": publication, "url": url, "ref": ref, "git_commit": strings.Repeat("e", 40)})
		c := inspect()
		if c.Publication != publication || strings.Contains(c.Summary(), "private.invalid") || strings.Contains(c.Summary(), "refs/") {
			t.Fatal("incorrect or unredacted receipt status")
		}
		if publication == "attempted-unconfirmed" && !strings.Contains(c.LastPush, "earlier capture") || publication == "confirmed" && !strings.Contains(c.LastPush, "confirmed for #2") {
			t.Fatalf("wrong confirmation: %+v", c)
		}
	}
}
