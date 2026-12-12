package sessionmap

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanRequiresProjectScopedRuntimeEvidence(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "bay", "DB", "db")
	dir := t.TempDir()
	path := filepath.Join(dir, "bay")
	script := `#!/bin/sh
case "$*" in
'list --json') printf '%s' "$REGISTRY";;
'plan --json db') printf '%s' "$OBS";;
*) touch "$UNEXPECTED"; exit 7;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SESSION_MAP_BAY", path)
	t.Setenv("BAY_HOME", fixtureBayRegistry(t, "db"))
	marker := filepath.Join(dir, "unexpected")
	t.Setenv("UNEXPECTED", marker)
	const registered = `[{"id":"db","phase":"running"}]`
	for _, tc := range []struct{ name, registry, observation, want string }{
		{"unknown registry", "null", "", "refuse"},
		{"verified absent", "[]", "", "refuse"},
		{"registry alone", registered, "{}", "refuse"},
		{"substituted project", registered, `{"version":1,"id":"other","runtime":"running","decision":"attach_or_start_guest_entry"}`, "refuse"},
		{"stale running registry", registered, `{"version":1,"id":"db","runtime":"stopped","decision":"cold_open"}`, "resume"},
		{"live", registered, `{"version":1,"id":"db","runtime":"running","decision":"attach_or_start_guest_entry"}`, "attach"},
		{"owner fenced", registered, `{"version":1,"id":"db","runtime":"stopped","decision":"blocked"}`, "refuse"},
		{"missing disk", registered, `{"version":1,"id":"db","runtime":"missing","decision":"blocked","reason":"disk missing; restore a verified backup"}`, "restore-required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("REGISTRY", tc.registry)
			t.Setenv("OBS", tc.observation)
			var p routePlan
			if err := json.Unmarshal([]byte(run(t, s, "plan", id, "--json")), &p); err != nil || p.Action != tc.want || p.ID != id || p.ObservedAt.IsZero() {
				t.Fatalf("%+v, %v", p, err)
			}
			if tc.want == "refuse" || tc.want == "restore-required" {
				// A regression could syscall.Exec; isolate the launcher from the test process.
				cmd := exec.Command(os.Args[0], "--map", s.path, "open", id)
				cmd.Env = append(os.Environ(), "SESSION_MAP_PANE_TEST=run")
				result, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(result), tc.want+":") {
					t.Fatalf("unsafe or unexplained open: %v, %s", err, result)
				}
			}
		})
	}
	run(t, s, "recipe", "--repo", "https://example.com/db.git", "--digest", strings.Repeat("a", 64), id)
	t.Setenv("REGISTRY", "[]")
	if r := run(t, s, "plan", "--json", id); !strings.Contains(r, "fresh-enrollment-available") || !strings.Contains(r, "approval is required") {
		t.Fatal(r)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("plan issued a mutating command", err)
	}
}

func TestPreviewIsPrivateReadOnlyAndCannotConfirmLaunch(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "Notes")
	d := t.TempDir()
	marker := filepath.Join(d, "would-have-run")
	run(t, s, "bind", id, d, "--", "/bin/touch", marker)
	raw := run(t, s, "plan", id, "--json")
	if strings.Contains(raw, d) || strings.Contains(raw, "touch") || !strings.Contains(raw, "local-launch") {
		t.Fatal(raw)
	}
	p := startPane(t, s, "")
	p.until(t, "[LOCAL UNCONFINED] Notes")
	p.send(t, "p")
	p.until(t, "ROUTE PREVIEW   /   Notes")
	p.until(t, "Nothing launched")
	p.send(t, "\r")
	p.until(t, "[LOCAL UNCONFINED] Notes")
	p.send(t, "q")
	p.finish(t)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview executed binding", err)
	}
	run(t, s, "unbind", id)
	if r := run(t, s, "plan", id); !strings.Contains(r, "refuse") {
		t.Fatal(r)
	}
}

func TestThreadLeaseExcludesOtherMapsAndAllowsReopen(t *testing.T) {
	s := sandbox(t)
	other := store{filepath.Join(t.TempDir(), "map"), s.private}
	lease, err := s.threadLease("same-native-id")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if _, err := other.threadLease("same-native-id"); !errors.Is(err, errThreadBusy) {
		t.Fatalf("duplicate writer: %v", err)
	}
	independent, err := other.threadLease("new-fork-id")
	if err != nil {
		t.Fatal(err)
	}
	independent.Close()
	lease.Close()
	next, err := other.threadLease("same-native-id")
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
}
