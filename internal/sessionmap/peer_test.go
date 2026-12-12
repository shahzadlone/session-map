package sessionmap

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/shahzadlone/session-map/internal/nativepeer"
)

// System ssh reopens key paths: use a genuinely private location even when
// a broader integration harness puts its compiler TMPDIR on a shared mount.
func peerTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "smap-peer-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
func peerTestKey() string {
	return base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20" + strings.Repeat("x", 32)))
}
func peerFixture(t *testing.T) (store, string, []string) {
	t.Helper()
	s := sandbox(t)
	id := run(t, s, "add", "bay", "portable name", "work")
	dir := peerTempDir(t)
	pub, key := filepath.Join(dir, "host.pub"), filepath.Join(dir, "identity")
	if err := os.WriteFile(pub, []byte("ssh-ed25519 "+peerTestKey()+" public only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("not a usable credential"), 0600); err != nil {
		t.Fatal(err)
	}
	return s, id, []string{"bind", "--host", "peer.example.invalid", "--user", "operator", "--host-key", pub, "--identity", key, "--project", "work", "--owner", strings.Repeat("a", 32), "--generation", "2", id}
}
func TestPeerPinNeverTravelsAndNeedsOperatorTarget(t *testing.T) {
	s, id, args := peerFixture(t)
	test := func(a []string, want bool) {
		t.Helper()
		err := s.peerCommand(a, io.Discard)
		if (err == nil) != want {
			t.Fatalf("accepted=%v error=%v", err == nil, err)
		}
	}
	bad := append([]string{}, args...)
	bad[10] = "other"
	test(bad, false)
	for _, v := range []string{"-Fother", "user@host", "a;false", "a%h", "alias\ncommand", "host:2222", ""} {
		bad := append([]string{}, args...)
		bad[2] = v
		test(bad, false)
	}
	test(args, true)
	tree, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{args[2], args[6], args[8], args[12], peerTestKey()} {
		if bytes.Contains(tree, []byte(v)) {
			t.Fatal("private approval in portable tree")
		}
	}
	e := entry{ID: id, Kind: "bay", Bay: "work"}
	obs, err := s.peerEvidence(e)
	if err != nil || obs == nil || obs.State != "unobserved" || !obs.ObservedAt.IsZero() {
		t.Fatalf("offline evidence %+v %v", obs, err)
	}
	copied := s
	copied.path = filepath.Join(filepath.Dir(s.path), "copy.json")
	if err := os.WriteFile(copied.path, tree, 0600); err != nil {
		t.Fatal(err)
	}
	obs, err = copied.peerEvidence(e)
	if err != nil || obs != nil {
		t.Fatal("copy inherited authority")
	}
	e.Bay = "changed"
	if obs, err = s.peerEvidence(e); err != nil || obs != nil {
		t.Fatal("changed project inherited peer")
	}
	test([]string{"unbind", id}, true)
	if _, err = os.Lstat(s.peerPinPath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("peer not removed")
	}
}
func TestPeerRefusesSubstitutionWhileAcquiringBayLock(t *testing.T) {
	dir := peerTempDir(t)
	for _, d := range []string{"projects", "locks"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	x := peerServer{peerTarget: peerTarget{"work", strings.Repeat("a", 32), 2}, root: dir, wantedVM: "bay-" + strings.Repeat("1", 20)}
	p := peerManifest{Version: 1, ID: "work", Owner: x.Owner, Generation: 2, VM: x.wantedVM, Phase: "running"}
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save := func() {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		write("projects/work.json", b)
	}
	write("owner", []byte(x.Owner+"\n"))
	write("locks/work.lock", nil)
	save()
	if _, err := x.effect(nativepeer.Registration); err != nil {
		t.Fatal(err)
	}
	p.Generation++
	save()
	n, err := x.effect(nativepeer.Fence)
	if err != nil || n != nativepeer.Mismatch || x.wire.VM != "" {
		t.Fatalf("replacement accepted: %+v %v", x.wire, err)
	}
	x.lock.Close()
	x.lock = nil
	f, err := x.projectLock()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	n, err = x.effect(nativepeer.Fence)
	if err != nil || n != nativepeer.Unavailable {
		t.Fatal("concurrent owner transition was not refused")
	}
	if x.lock != nil {
		x.lock.Close()
	}
}
func TestPeerContradictoryPlanIsNotLive(t *testing.T) {
	for _, tc := range []struct {
		v       int
		same    bool
		g       uint64
		r, p, d string
		want    int
	}{
		{1, true, 1, "running", "running", "attach_or_start_guest_entry", nativepeer.Running},
		{1, true, 1, "stopped", "running", "cold_open", nativepeer.Stopped},
		{1, true, 1, "running", "retired", "attach_or_start_guest_entry", nativepeer.Blocked},
		{1, true, 1, "stopped", "running", "attach_or_start_guest_entry", nativepeer.Blocked},
		{1, true, 1, "running", "running", "cold_open", nativepeer.Blocked},
		{1, false, 1, "running", "running", "attach_or_start_guest_entry", nativepeer.Mismatch},
		{1, true, 2, "running", "running", "attach_or_start_guest_entry", nativepeer.Mismatch},
		{2, true, 1, "running", "running", "attach_or_start_guest_entry", nativepeer.Unavailable},
	} {
		if got := nativepeer.State(tc.v, tc.same, tc.g, 1, tc.r, tc.p, tc.d); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}
