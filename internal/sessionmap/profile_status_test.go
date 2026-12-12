package sessionmap

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Build only the directories and links an already initialized local runtime
// has. Never invoke a VM. Refuse to use or remove a preexisting /tmp alias.
func profileRuntimePathsFixture(t *testing.T, root string) {
	t.Helper()
	for _, dir := range []string{"profiles", "runtime/home", "runtime/lib", "runtime/images", "runtime/tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	alias := bayRuntimeAlias(root)
	if err := os.Mkdir(alias, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(filepath.Join(alias, "m")); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
		if err := os.Remove(alias); err != nil {
			t.Error(err)
		}
	})
	fw := os.Getenv("BAY_MSB_FIRMWARE")
	if fw == "" {
		fw = filepath.Join(filepath.Dir(os.Getenv("BAY_MSB")), "libkrunfw.so.5.6.1")
	}
	for path, target := range map[string]string{filepath.Join(alias, "m"): filepath.Join(root, "runtime"),
		filepath.Join(root, "runtime/lib/libkrunfw.so.5"): fw, filepath.Join(root, "runtime/lib/libkrunfw.so"): "libkrunfw.so.5"} {
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
}

func profileRuntimeFixture(t *testing.T, root string) {
	t.Helper()
	profileRuntimePathsFixture(t, root)
	dir := filepath.Join(root, "runtime/db")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"msb.db", "msb.db.migration.lock"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture-only"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileObservesControllerNotGuest(t *testing.T) {
	s, id, root := checkpointFixture(t)
	p := filepath.Join(t.TempDir(), "bay")
	script := `#!/bin/sh
if [ "$#" = 2 ] && [ "$1" = list ] && [ "$2" = --json ]; then printf '%s' "$PROFILE_LIST"; exit; fi
if [ "$#" = 3 ] && [ "$1" = plan ] && [ "$2" = --json ] && [ "$3" = db ]; then printf '%s' "$PROFILE_PLAN"; exit; fi
touch "$BAY_HOME/unexpected-command"
exit 9
`
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SESSION_MAP_BAY", p)
	d, a := strings.Repeat("1", 64), strings.Repeat("a", 64)
	row := map[string]any{"version": 1, "id": "db", "profile": "@stable", "network": "balanced", "entry_kind": "shell", "image": d, "entry": []string{"secret.exe"}, "cwd": "/secret"}
	list, err := json.Marshal([]any{row})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROFILE_LIST", string(list))
	var buf bytes.Buffer
	if err := s.profileCommand([]string{id, "--json"}, &buf); err != nil {
		t.Fatal(err)
	}
	var registry ProfileStatus
	if err := json.Unmarshal(buf.Bytes(), &registry); err != nil || registry.Profile != "following" || registry.State != "observed-only" || registry.Resolved != "" || !strings.Contains(registry.Source, "registry") || strings.Contains(buf.String(), "secret") {
		t.Fatal("registry-only evidence mislabeled or exposed", err, registry)
	}
	if _, err := os.Stat(filepath.Join(root, "runtime")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status initialized the runtime")
	}
	profileRuntimeFixture(t, root)
	for _, tc := range []struct{ sel, applied, resolved, mode, profile, state string }{
		{"", "", "", "", "none", "no-profile"},
		{d, "", d, "none", "pinned", "pending-cold-open"},
		{"@stable", a, d, "exec", "following", "pending-cold-open"},
		{"@stable", a, a, "pi", "following", "matches-recorded-application"},
		{a, a, a, "shell", "pinned", "matches-recorded-application"},
		{"@stable", a, "", "omp", "following", "unresolved"},
	} {
		plan := map[string]any{"id": "db", "version": 1, "network": "off", "profile_selection": tc.sel, "applied_profile": tc.applied, "resolved_profile": tc.resolved, "entry_kind": tc.mode, "image": d, "entry_argv": []string{"secret.exe"}, "guest_cwd": "/secret", "reason": "secret conflict"}
		raw, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("PROFILE_PLAN", string(raw))
		before := time.Now()
		buf.Reset()
		if err := s.profileCommand([]string{"--json", id}, &buf); err != nil {
			t.Fatal(err)
		}
		var st ProfileStatus
		if err := json.Unmarshal(buf.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Bay != "db" || st.Profile != tc.profile || st.State != tc.state || st.Selection != tc.sel || st.Resolved != tc.resolved || st.Applied != tc.applied || st.Network != "off" || st.Image != d || !strings.Contains(st.Source, "plan") || st.ObservedAt.Before(before) || st.ObservedAt.After(time.Now()) {
			t.Fatalf("wrong evidence: %+v", st)
		}
		if tc.mode == "" && st.EntryMode != "unspecified" || tc.mode != "" && st.EntryMode != tc.mode || strings.Contains(buf.String()+st.Summary(), "secret") {
			t.Fatal("unexpected entry inference or disclosure")
		}
	}
	base := map[string]any{"id": "db", "version": 1, "network": "open", "profile_selection": d, "applied_profile": "", "resolved_profile": d, "entry_kind": "exec", "image": d}
	for key, bad := range map[string]any{"id": "different", "version": 2, "network": "secret", "profile_selection": "@../../secret", "applied_profile": nil, "resolved_profile": a, "entry_kind": "secret", "image": "secret"} {
		old := base[key]
		base[key] = bad
		raw, err := json.Marshal(base)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("PROFILE_PLAN", string(raw))
		buf.Reset()
		if err := s.profileCommand([]string{id}, &buf); err == nil || strings.Contains(err.Error(), "secret") || buf.Len() != 0 {
			t.Fatal("did not safely reject contradictory or malformed "+key, err)
		}
		base[key] = old
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected-command")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status issued an unexpected command", err)
	}
}
