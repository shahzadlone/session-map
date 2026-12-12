package sessionmap

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func recoveryRun(t *testing.T, s store, args ...string) string {
	t.Helper()
	var b bytes.Buffer
	if err := s.recoveryCommand(args, &b); err != nil {
		t.Fatalf("%s: %v", args[0], err)
	}
	return b.String()
}
func recoveryDeny(t *testing.T, s store, args ...string) error {
	t.Helper()
	var b bytes.Buffer
	err := s.recoveryCommand(args, &b)
	if err == nil || b.Len() != 0 {
		t.Fatalf("unexpected success/output for recovery %s: %v", args[0], b.String())
	}
	return err
}
func recoveryFixtureWrite(t *testing.T, name string, b []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(name, b, mode); err != nil {
		t.Fatal(err)
	}
}
func recoveryFakeBay(t *testing.T, body string) {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"projects", "images", "locks"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	recoveryFixtureWrite(t, filepath.Join(root, "owner"), []byte(strings.Repeat("a", 32)+"\n"), 0600)
	recoveryFixtureWrite(t, filepath.Join(root, "locks", "alpha.lock"), nil, 0600)
	t.Setenv("BAY_HOME", root)
	profileRuntimeFixture(t, root)
	p := filepath.Join(t.TempDir(), "bay")
	recoveryFixtureWrite(t, p, []byte("#!/bin/sh\nset -eu\n"+body), 0700)
	t.Setenv("SESSION_MAP_BAY", p)
}

const recoveryRegistryScript = `case "$1 $2" in
 'list --json') printf '%s' "$LIST";;
 'plan --json') test "$3" = 'alpha'; printf '%s' "$PLAN";;
 *) exit 11;;
esac
`

func recoverySingle(t *testing.T, s store, id string) RecoveryStatus {
	t.Helper()
	var q RecoveryStatus
	if err := json.Unmarshal([]byte(recoveryRun(t, s, "status", "--json", id)), &q); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestRecoveryRealBayVerifiedLibraryAndMove(t *testing.T) {
	real := os.Getenv("SESSION_MAP_TEST_BAY")
	if real == "" || runtime.GOARCH != "amd64" {
		t.Skip("set SESSION_MAP_TEST_BAY to test the real Bay verifier with synthetic amd64 archives")
	}
	s := sandbox(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BAY_HOME", filepath.Join(dir, "no-registry"))
	t.Setenv("SESSION_MAP_BAY", real)
	a := run(t, s, "add", "bay", "A", "alpha")
	b := run(t, s, "add", "bay", "B", "bravo")
	c := run(t, s, "add", "bay", "C", "charlie")
	key := filepath.Join(dir, "never-log-key-path")
	bad := key + "-wrong"
	recoveryFixtureWrite(t, key, bytes.Repeat([]byte{11}, 32), 0600)
	recoveryFixtureWrite(t, bad, bytes.Repeat([]byte{12}, 32), 0600)
	wire, err := os.ReadFile("testdata/recovery/library.bay")
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "selected-library")
	recoveryFixtureWrite(t, archive, wire, 0600)
	err = recoveryDeny(t, s, "verify", "--key", bad, a, archive)
	if strings.Contains(err.Error(), bad) {
		t.Fatal("key path disclosed")
	}
	corrupt := filepath.Join(dir, "corrupt")
	recoveryFixtureWrite(t, corrupt, wire[:len(wire)-1], 0600)
	recoveryDeny(t, s, "verify", "--key", key, a, corrupt)
	recoveryDeny(t, s, "verify", "--key", key, c, archive)
	if _, err = os.Stat(s.recoveryPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failure published history", err)
	}
	sum := sha256.Sum256(wire)
	digest := hex.EncodeToString(sum[:])
	var r RecoveryReceipt
	if err = json.Unmarshal([]byte(recoveryRun(t, s, "verify", "--all", "--key", key, "--source-label", "fixture", "--backup-at", "2020-01-01T00:00:00Z", archive)), &r); err != nil || r.SHA256 != digest || r.Kind != "backup" || len(r.Projects) != 2 || r.SourceLabel != "fixture" || r.VerifiedAt == r.OperatorBackupAt {
		t.Fatal(r, err)
	}
	recoveryRun(t, s, "attest-drill", "--sha256", digest, b)
	recoveryDeny(t, s, "attest-drill", "--sha256", digest, c)
	if err = json.Unmarshal([]byte(recoveryRun(t, s, "verify", "--key", key, a, "testdata/recovery/move.bay")), &r); err != nil || r.Kind != "move" || r.Destination != strings.Repeat("b", 32) {
		t.Fatal(r, err)
	}
	recoveryDeny(t, s, "attest-drill", "--sha256", r.SHA256, a)
	if _, err = os.Stat(filepath.Join(dir, "no-registry")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("verification accessed a registry", err)
	}
	// Status must neither read keys/archives nor imply that an old receipt is a live file.
	if err = os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	recoveryFakeBay(t, recoveryRegistryScript)
	t.Setenv("LIST", "[]")
	qa, qb, qc := recoverySingle(t, s, a), recoverySingle(t, s, b), recoverySingle(t, s, c)
	if qa.Move == nil || qa.State != "move-recorded" || qa.Backup == nil || qa.Drill != nil || qb.State != "backup-only" || qb.Backup.SHA256 != digest || qb.Drill == nil || !qb.DrillMatchesBackup || qc.Backup != nil || qc.State != "unknown" {
		t.Fatal(qa, qb, qc)
	}
	raw, err := os.ReadFile(s.recoveryPath())
	st, staterr := os.Stat(s.recoveryPath())
	if err != nil || staterr != nil || st.Mode().Perm() != 0600 || bytes.Contains(raw, []byte(dir)) || bytes.Contains(raw, bytes.Repeat([]byte{11}, 32)) {
		t.Fatal("private receipt boundary", err, staterr)
	}
}

func TestRecoveryPinnedBytesMapAndDrillIdentity(t *testing.T) {
	s := sandbox(t)
	dir := t.TempDir()
	a := run(t, s, "add", "bay", "Label", "alpha")
	path := filepath.Join(dir, "operator-archive")
	t.Setenv("ORIGINAL", path)
	t.Setenv("MAPFILE", s.path)
	t.Setenv("REPLACE_MAP", "")
	t.Setenv("LIST", "[]")
	t.Setenv("INVENTORY", `{"kind":"backup","projects":["alpha"]}`)
	recoveryFakeBay(t, `if [ "$1" = 'verify' ]; then
 test "$2" = '--key'; test "$4" != "$ORIGINAL"; printf 'substituted' > "$ORIGINAL"; test "$(cat "$4")" = "$EXPECT"; if [ -n "$REPLACE_MAP" ]; then cp "$REPLACE_MAP" "$MAPFILE"; fi; printf '%s' "$INVENTORY"; exit
fi
`+recoveryRegistryScript)
	verify := func(text string) {
		t.Helper()
		recoveryFixtureWrite(t, path, []byte(text), 0600)
		t.Setenv("EXPECT", text)
	}
	verify("first")
	recoveryRun(t, s, "verify", "--key", "explicit-key", a, path)
	h := sha256.Sum256([]byte("first"))
	digest := fmt.Sprintf("%x", h)
	recoveryRun(t, s, "attest-drill", "--sha256", digest, a)
	verify("second")
	recoveryRun(t, s, "verify", "--key", "explicit-key", a, path)
	q := recoverySingle(t, s, a)
	if q.Drill == nil || q.Drill.SHA256 != digest || q.DrillMatchesBackup || q.Backup.SHA256 == digest {
		t.Fatal(q)
	}
	verify("third")
	t.Setenv("INVENTORY", `{"kind":"backup","projects":["alpha"],"key":"hidden"}`)
	recoveryDeny(t, s, "verify", "--key", "explicit-key", a, path)
	verify("fourth")
	t.Setenv("INVENTORY", `{"kind":"backup","projects":["alpha","alpha"]}`)
	recoveryDeny(t, s, "verify", "--key", "explicit-key", a, path)
	verify("swap")
	t.Setenv("INVENTORY", `{"kind":"backup","projects":["alpha"]}`)
	t1, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	stale := t1.Entries[0]
	copyStore, err := locations(filepath.Join(dir, "copied-map.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = save(copyStore.path, t1); err != nil {
		t.Fatal(err)
	}
	if known, err := copyStore.recoveryKnown(stale); err != nil || known {
		t.Fatal("portable copy inherited private receipt", err)
	}
	t1.Entries[0].Bay = "delta"
	b, err := json.Marshal(t1)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(dir, "replacement.json")
	recoveryFixtureWrite(t, replacement, b, 0600)
	t.Setenv("REPLACE_MAP", replacement)
	recoveryDeny(t, s, "verify", "--key", "explicit-key", a, path)
	if _, err = s.recoveryStatus(stale); err == nil {
		t.Fatal("stale target remained eligible for recovery status")
	}
	q = recoverySingle(t, s, a)
	if q.Project != "delta" || q.Backup != nil || q.Drill != nil {
		t.Fatal(q)
	}
	l, err := s.readRecoveryLedger()
	if err != nil || len(l.Verifications) != 2 {
		t.Fatal(l, err)
	}
}

// Exercises genuine bay list / plan against a disposable, explicitly initialized
// registry and native census. No guest, network or personal registry is involved.
func TestRecoveryRealBayMissingDiskAndPriorOwner(t *testing.T) {
	bay, msb := os.Getenv("SESSION_MAP_TEST_BAY"), os.Getenv("SESSION_MAP_TEST_MSB")
	if bay == "" || msb == "" {
		t.Skip("set SESSION_MAP_TEST_BAY and SESSION_MAP_TEST_MSB for native census")
	}
	s := sandbox(t)
	dir := t.TempDir()
	root := filepath.Join(dir, "bay")
	t.Setenv("HOME", dir)
	t.Setenv("BAY_HOME", root)
	t.Setenv("SESSION_MAP_BAY", bay)
	t.Setenv("BAY_MSB", msb)
	t.Setenv("BAY_MSB_FIRMWARE", "")
	id := run(t, s, "add", "bay", "Fixture", "alpha")
	if q := recoverySingle(t, s, id); q.State != "unknown" {
		t.Fatal("inferred absence without registry", q)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status initialized a registry", err)
	}
	command := func(argv ...string) string {
		t.Helper()
		b, err := exec.Command(bay, argv...).CombinedOutput()
		if err != nil {
			t.Fatalf("fixture: %v: %s", err, b)
		}
		return strings.TrimSpace(string(b))
	}
	owner := command("init")
	p := map[string]any{"version": 1, "id": "alpha", "vm": "bay-0123456789abcdef0123", "owner": owner, "generation": 4, "phase": "stopped", "memory_mib": 128, "cpus": 1, "image": strings.Repeat("0", 64), "network": "off"}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	recoveryFixtureWrite(t, filepath.Join(root, "projects", "alpha.json"), b, 0600)
	// Initialize this disposable runtime explicitly, not as a side effect of status.
	x := peerServer{root: root}
	alias := filepath.Dir(x.alias())
	if _, err := os.Lstat(alias); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected preexisting fixture alias")
	}
	t.Cleanup(func() { os.Remove(filepath.Join(alias, "m")); os.Remove(alias) })
	command("plan", "--json", "alpha")
	q := recoverySingle(t, s, id)
	if q.State != "missing-disk" || q.Generation != 4 || q.Owner != owner {
		t.Fatal(q)
	}
	recoveryRun(t, s, "record-owner", id)
	t.Setenv("BAY_HOME", filepath.Join(dir, "new-uninitialized-registry"))
	q = recoverySingle(t, s, id)
	if q.State != "unknown" || q.Owner != "" || q.LastOwner == nil || q.LastOwner.Owner != owner {
		t.Fatal(q)
	}
	m, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	known, err := s.recoveryKnown(m.Entries[m.index(id)])
	if !known || err != nil {
		t.Fatal("lost explicit ownership history", err)
	}
}

func TestRecoveryHintsSuppressOnlyAffectedFreshLabels(t *testing.T) {
	s, peerID, bind := peerFixture(t)
	if err := s.peerCommand(bind, io.Discard); err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("a", 64)
	newRow := func(n int, bay string) entry {
		return entry{ID: fmt.Sprintf("%032x", n), Kind: "bay", Bay: bay, Digest: pin}
	}
	registered, unpinned := newRow(1, "registered"), newRow(2, "unpinned")
	unpinned.Digest = ""
	backup, previousOwner, changed := newRow(3, "alpha"), newRow(4, "bravo"), newRow(5, "new")
	invalidPin, fresh := newRow(6, "invalid"), newRow(7, "fresh")
	peer := entry{ID: peerID, Kind: "bay", Bay: "work", Digest: pin}
	rows := []entry{registered, unpinned, backup, previousOwner, changed, invalidPin, fresh, peer}
	at := recoveryNow()
	l := recoveryLedger{
		Version: 1,
		Verifications: []recoveryVerification{{
			Receipt: RecoveryReceipt{
				recoveryInventory: recoveryInventory{Kind: "backup", Projects: []string{"alpha", "old", "registered", "unpinned"}},
				VerifiedAt:        at, SHA256: strings.Repeat("d", 64),
			},
			Entries: map[string]string{backup.ID: "alpha", changed.ID: "old", registered.ID: "registered", unpinned.ID: "unpinned"},
		}},
		Owners: []RecoveryOwner{{Entry: previousOwner.ID, Project: "bravo", Owner: strings.Repeat("b", 32), Generation: 3, Phase: "stopped", ObservedAt: at}},
	}
	if err := savePrivate(s.recoveryPath(), l); err != nil {
		t.Fatal(err)
	}
	recoveryFixtureWrite(t, s.peerPinPath(invalidPin.ID), []byte(`{"unknown":true}`), 0600)
	phases := map[string]string{"registered": "stopped"}
	hints, err := s.recoveryHints(rows, phases)
	if err != nil || len(hints) != 4 || !hints[backup.ID] || !hints[previousOwner.ID] || !hints[invalidPin.ID] || !hints[peerID] {
		t.Fatal(hints, err)
	}
	peer.Bay = "substituted"
	hints, err = s.recoveryHints([]entry{peer}, phases)
	if err != nil || len(hints) != 0 {
		t.Fatal("substituted route inherited peer evidence", hints, err)
	}
	recoveryFixtureWrite(t, s.recoveryPath(), []byte(`{"unknown":true}`), 0600)
	if _, err = s.recoveryHints(rows, phases); err == nil {
		t.Fatal("unreadable shared history treated as no evidence")
	}
	for _, tc := range []struct {
		rows   []entry
		phases map[string]string
	}{{rows, nil}, {[]entry{registered, unpinned}, phases}} {
		if hints, err = s.recoveryHints(tc.rows, tc.phases); err != nil || len(hints) != 0 {
			t.Fatal("consulted ledger without eligible rows", hints, err)
		}
	}
}

func TestRecoveryInvalidRegistryCannotProveFresh(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "bay", "A", "alpha")
	recoveryFakeBay(t, recoveryRegistryScript)
	run(t, s, "recipe", "--repo", "https://example.com/fresh", "--digest", strings.Repeat("c", 64), id)
	t.Setenv("LIST", "[]")
	if q := recoverySingle(t, s, id); q.State != "fresh-only" {
		t.Fatal(q)
	}
	for _, list := range []string{`null`, `[{"id":"other"}]`, `[{"id":"other","phase":"future","owner":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","generation":1}]`, `[{"id":"other","phase":"retired","owner":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","generation":1,"destination":"tampered"}]`} {
		t.Setenv("LIST", list)
		if q := recoverySingle(t, s, id); q.State != "unknown" {
			t.Fatalf("malformed registry admitted fresh: %+v", q)
		}
	}
}

func TestRecoveryLocalOwnershipAndStaleEvidence(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "bay", "A", "alpha")
	recoveryFakeBay(t, recoveryRegistryScript)
	owner := strings.Repeat("a", 32)
	dest := strings.Repeat("b", 32)
	set := func(phase, runtime, decision, reason, destination string, gen int) {
		t.Helper()
		row := map[string]any{"id": "alpha", "owner": owner, "phase": phase, "generation": gen, "destination": destination}
		b, _ := json.Marshal([]any{row})
		t.Setenv("LIST", string(b))
		p := map[string]any{"id": "alpha", "owner": owner, "phase": phase, "generation": gen, "version": 1, "runtime": runtime, "decision": decision, "reason": reason, "extra": "not displayed"}
		b, _ = json.Marshal(p)
		t.Setenv("PLAN", string(b))
	}
	set("running", "running", "attach_or_start_guest_entry", "", "", 4)
	q := recoverySingle(t, s, id)
	if q.State != "local-running" || q.Owner != owner || q.Generation != 4 {
		t.Fatal(q)
	}
	set("running", "stopped", "cold_open", "", "", 4)
	if q = recoverySingle(t, s, id); q.State != "local-stopped" {
		t.Fatal(q)
	}
	for _, substitution := range []struct{ old, new string }{{`"id":"alpha"`, `"id":"beta"`}, {`"generation":4`, `"generation":3`}, {`"owner":"` + owner + `"`, `"owner":"` + dest + `"`}, {`"phase":"running"`, `"phase":"stopped"`}, {`"decision":"cold_open"`, `"decision":"future"`}, {`"runtime":"stopped"`, `"runtime":"running"`}} {
		set("running", "stopped", "cold_open", "", "", 4)
		t.Setenv("PLAN", strings.Replace(os.Getenv("PLAN"), substitution.old, substitution.new, 1))
		q = recoverySingle(t, s, id)
		if q.State != "unknown" || q.Owner != "" {
			t.Fatal(substitution, q)
		}
	}
	set("retiring", "stopped", "blocked", "refusing automatic launch", "", 5)
	if q = recoverySingle(t, s, id); q.State != "moving" {
		t.Fatal(q)
	}
	set("retired", "stopped", "blocked", "refusing automatic launch", dest, 5)
	q = recoverySingle(t, s, id)
	if q.State != "elsewhere" || q.Destination != dest {
		t.Fatal(q)
	}
	recoveryRun(t, s, "record-owner", id)
	set("stopped", "stopped", "cold_open", "", "", 4)
	q = recoverySingle(t, s, id)
	if q.State != "conflict" || q.LastOwner == nil || q.LastOwner.Destination != dest {
		t.Fatal(q)
	}
	m, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	e := m.Entries[m.index(id)]
	blocked, err := s.recoveryVeto(e)
	if err != nil || !blocked {
		t.Fatal("rollback allowed", err)
	}
	recoveryDeny(t, s, "record-owner", id)
	if known, err := s.recoveryKnown(e); err != nil || !known {
		t.Fatal("forgot prior owner", err)
	}
	owner = dest
	set("stopped", "stopped", "cold_open", "", "", 5)
	blocked, err = s.recoveryVeto(e)
	if err != nil || blocked {
		t.Fatal("valid destination blocked", err)
	}
	t.Setenv("LIST", "[]")
	run(t, s, "recipe", "--repo", "https://example.com/project", "--digest", strings.Repeat("b", 64), id)
	if q = recoverySingle(t, s, id); q.State != "unknown" {
		t.Fatal("old owner observation became fresh-only", q)
	}
	// Malformed/more privileged private state fails closed; no fallback to fresh.
	recoveryFixtureWrite(t, s.recoveryPath(), []byte(`{"version":1,"injected":true}`), 0600)
	if _, err = s.recoveryKnown(e); err == nil {
		t.Fatal("malformed evidence treated as absent")
	}
	if err = s.recoveryCommand([]string{"status", id}, io.Discard); err == nil {
		t.Fatal("malformed evidence accepted")
	}
}
