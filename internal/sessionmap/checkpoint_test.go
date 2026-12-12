package sessionmap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func checkpointFixture(t *testing.T) (store, string, string) {
	t.Helper()
	s := sandbox(t)
	id := run(t, s, "add", "bay", "db", "db")
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"projects", "images", "locks"} {
		if err := os.Mkdir(filepath.Join(d, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"locks/db.lock", "owner"} {
		if err := os.WriteFile(filepath.Join(d, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(t.TempDir(), "bay")
	script := `#!/bin/sh
if [ "$#" = 4 ] && [ "$1" = checkpoint ] && [ "$2" = --id ] && [ "$3" = db ] && [ "$4" = --status ]; then
  printf '%s\n' "$CHECKPOINT_JSON"
  exit 0
fi
: > "$BAY_HOME/unexpected-command"
exit 9
`
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BAY_HOME", d)
	t.Setenv("SESSION_MAP_BAY", p)
	return s, id, d
}

func TestCheckpointReportsIndependentEvidence(t *testing.T) {
	s, id, dir := checkpointFixture(t)
	before, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	const url = `https://operator:secret@redact.invalid/private.git`
	const ref = `refs/heads/bay-wip/db/private-autosave-0000000000000002-111111111111111111111111`
	digest, oldDigest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, publication, push, newer string
		sequence                      uint64
		destination, earlier, current bool
	}{
		{"empty", "never-captured", "none confirmed", "no autosave observation", 0, false, false, false},
		{"local", "local-only", "none confirmed", "unknown since capture", 1, false, false, false},
		{"strict off", "strict-off", "earlier capture (bundle bbbb", "later local capture", 2, false, true, false},
		{"no intent", "not-attempted", "none confirmed", "unknown since capture", 2, true, false, false},
		{"uncertain", "attempted-unconfirmed", "earlier capture (bundle bbbb", "later local capture", 2, true, true, false},
		{"first attempt uncertain", "attempted-unconfirmed", "none confirmed", "unknown since capture", 1, true, false, false},
		{"acknowledged", "confirmed", "confirmed for #2 (bundle aaaa", "unknown since capture", 2, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := map[string]any{"sequence": tc.sequence, "publication": tc.publication,
				"fingerprint": map[string]string{"parent_head": "", "worktree": ""}, "credential": "redacted-extra"}
			if tc.sequence != 0 {
				record["bundle_sha256"] = digest
				record["fingerprint"] = map[string]string{"parent_head": strings.Repeat("c", 40), "worktree": strings.Repeat("d", 40)}
			}
			if tc.destination {
				record["url"], record["ref"] = url, ref
			}
			if tc.earlier || tc.current {
				lastRef, lastBundle := ref, digest
				if tc.earlier {
					lastRef, lastBundle = "refs/heads/bay-wip/db/private-autosave-0000000000000001-222222222222222222222222", oldDigest
				}
				record["last_confirmed"] = map[string]string{"status": "confirmed", "bundle_sha256": lastBundle, "url": url, "ref": lastRef}
			}
			raw, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHECKPOINT_JSON", string(raw))
			start := time.Now().UTC()
			var out bytes.Buffer
			if err := s.checkpointCommand([]string{id, "--json"}, &out); err != nil {
				t.Fatal(err)
			}
			var got CheckpointStatus
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.ID != id || got.Sequence != tc.sequence || got.Publication != tc.publication || !strings.Contains(got.LastPush, tc.push) || !strings.Contains(got.NewerWork, tc.newer) {
				t.Fatalf("wrong autosave evidence: %+v", got)
			}
			if got.ObservedAt.Before(start) || got.ObservedAt.After(time.Now()) || !strings.Contains(got.Source, "local Bay") || !strings.Contains(got.observationAge(got.ObservedAt.Add(6*time.Minute)), "stale observation") {
				t.Fatalf("observation freshness or provenance lost: %+v", got)
			}
			if tc.sequence != 0 && !strings.Contains(got.LocalCheckpoint, fmt.Sprintf("#%d (bundle aaaa", tc.sequence)) || tc.sequence == 0 && got.LocalCheckpoint != "none recorded" {
				t.Fatal(got.LocalCheckpoint)
			}
			for _, output := range []string{out.String(), got.Summary()} {
				for _, unsafe := range []string{"redact.invalid", "private-autosave", "refs/heads", "secret", "redacted-extra"} {
					if strings.Contains(output, unsafe) {
						t.Fatal("leaked backend data")
					}
				}
			}
		})
	}
	after, err := os.ReadFile(s.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("status changed portable map", err)
	}
	for _, p := range []string{s.bindingsPath(), filepath.Join(dir, "unexpected-command")} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("status created unexpected state", err)
		}
	}
}

func TestCheckpointRefusesAmbiguousJournal(t *testing.T) {
	s, id, _ := checkpointFixture(t)
	d := strings.Repeat("1", 64)
	for _, row := range []string{
		`null`, `{}`, `{"publication":"never-captured"}`, `{"sequence":1,"publication":"never-captured"}`,
		`{"sequence":1,"publication":"local-only","bundle_sha256":"secret"}`,
		fmt.Sprintf(`{"sequence":9,"publication":"secret","bundle_sha256":%q}`, d),
		fmt.Sprintf(`{"sequence":9,"publication":"confirmed","bundle_sha256":%q,"url":"secret","ref":"r"}`, d),
		fmt.Sprintf(`{"sequence":9,"publication":"confirmed","bundle_sha256":%q,"url":"secret","ref":"r","last_confirmed":{"status":"confirmed","bundle_sha256":%q,"url":"secret","ref":"other"}}`, d, d),
		fmt.Sprintf(`{"sequence":9,"publication":"local-only","bundle_sha256":%q,"last_confirmed":{"status":"attempted-unconfirmed","bundle_sha256":%q,"url":"secret","ref":"r"}}`, d, d),
	} {
		t.Setenv("CHECKPOINT_JSON", row)
		var out bytes.Buffer
		if err := s.checkpointCommand([]string{"--json", id}, &out); err == nil || strings.Contains(err.Error(), "secret") || out.Len() != 0 {
			t.Fatal("did not refuse or redact contradictory journal", err)
		}
	}
}

func TestCheckpointMissingAuthorityDoesNotInitializeBay(t *testing.T) {
	s, id, root := checkpointFixture(t)
	missing := filepath.Join(root, "absent")
	t.Setenv("BAY_HOME", missing)
	var out bytes.Buffer
	if err := s.checkpointCommand([]string{id}, &out); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatal("absent registry treated as no previous push", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status initialized a registry", err)
	}
	t.Setenv("BAY_HOME", root)
	if err := os.Remove(filepath.Join(root, "locks/db.lock")); err != nil {
		t.Fatal(err)
	}
	if err := s.checkpointCommand([]string{id}, &out); err == nil || !strings.Contains(err.Error(), "project lock") {
		t.Fatal("status requested with no preexisting project lock", err)
	}
	if _, err := os.Stat(filepath.Join(root, "locks/db.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status created a project lock", err)
	}
	for _, e := range []entry{{Kind: "local", ID: id, Bay: "db"}, {Kind: "bay", ID: id, Bay: "../db"}} {
		if _, err := s.checkpointStatus(e); err == nil || !strings.Contains(err.Error(), "Bay leaf") {
			t.Fatal("invalid subject accepted", err)
		}
	}
}
