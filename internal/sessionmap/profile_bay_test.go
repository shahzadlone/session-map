package sessionmap

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Uses only a disposable registry, a synthetic registered project and a real
// MSB list of an empty backing store. No sandbox image or guest is necessary.
func TestProfileRealBayPlan(t *testing.T) {
	bay, msb := os.Getenv("SESSION_MAP_TEST_BAY"), os.Getenv("SESSION_MAP_TEST_MSB")
	if bay == "" || msb == "" {
		t.Skip("set SESSION_MAP_TEST_BAY and SESSION_MAP_TEST_MSB to trusted absolute executables")
	}
	if !filepath.IsAbs(bay) || !filepath.IsAbs(msb) {
		t.Fatal("test executables must be absolute")
	}
	s, id, root := checkpointFixture(t)
	t.Setenv("SESSION_MAP_BAY", bay)
	t.Setenv("BAY_MSB", msb)
	t.Setenv("BAY_MSB_FIRMWARE", filepath.Join(filepath.Dir(msb), "libkrunfw.so.5.6.1"))
	owner := strings.Repeat("4", 32)
	if err := os.WriteFile(filepath.Join(root, "owner"), []byte(owner+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("4", 64)
	project := map[string]any{"version": 1, "owner": owner, "generation": 1, "id": "db", "vm": "bay-fixture", "phase": "stopped", "image": digest, "network": "off", "memory_mib": 256, "cpus": 1, "entry_kind": "exec", "entry": []string{"private-argv"}, "profile": "@unpublished"}
	record, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "projects/db.json")
	if err := os.WriteFile(manifest, record, 0600); err != nil {
		t.Fatal(err)
	}
	e := entry{ID: id, Kind: "bay", Bay: "db"}
	r, err := s.profileStatus(e)
	if err != nil || r.State != "observed-only" || r.Network != "off" || r.Selection != "@unpublished" || r.EntryMode != "exec" {
		t.Fatalf("expected only registry evidence: %+v, %v", r, err)
	}
	profileRuntimePathsFixture(t, root)
	r, err = s.profileStatus(e)
	if err != nil || r.State != "observed-only" {
		t.Fatalf("uninitialized runtime database triggered a probe: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(root, "runtime/db")); !os.IsNotExist(err) {
		t.Fatal("status initialized MSB's runtime database", err)
	}
	// Explicitly initialize the disposable empty census in the fixture, not
	// by asking Session Map for status. No VM or image is created.
	seed := exec.Command(msb, "--local", "list", "--format", "json")
	seed.Dir = filepath.Join(root, "runtime/home")
	seed.Env = []string{"HOME=" + seed.Dir, "MSB_HOME=" + filepath.Join(bayRuntimeAlias(root), "m"), "TMPDIR=" + filepath.Join(root, "runtime/tmp"), "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	if err := seed.Run(); err != nil {
		t.Fatal("initialize disposable MSB census:", err)
	}
	p, err := s.profileStatus(e)
	if err != nil || p.State != "unresolved" || p.Resolved != "" || !strings.Contains(p.Source, "plan") || strings.Contains(p.Summary(), "private-argv") {
		t.Fatalf("expected actual unresolved plan: %+v, %v", p, err)
	}
	after, err := os.ReadFile(manifest)
	if err != nil || !bytes.Equal(after, record) {
		t.Fatal("status changed registered project", err)
	}
}
