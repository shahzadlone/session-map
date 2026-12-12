package sessionmap

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Structure and image entry taken from a Pi 1.9.1 SessionManager-created
// offline fixture. Use synthetic content and the test's actual directory.
const piID = "00000000-0000-4000-8000-000000000001"
const piOtherID = "00000000-0000-4000-8000-000000000002"
const piPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMBAAcyUPEAAAAASUVORK5CYII="

func piFixture(cwd, id string) string {
	return fmt.Sprintf(`{"type":"session","version":3,"id":%q,"timestamp":"2026-12-12T07:01:37.047Z","cwd":%q}
{"type":"message","id":"e59fd63c","parentId":null,"timestamp":"2026-12-12T07:01:37.047Z","message":{"role":"user","timestamp":1,"content":[{"type":"text","text":"selected"},{"type":"image","mimeType":"image/png","data":%q}]}}
`, id, cwd, piPNG)
}

func piWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}
func piAbsent(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatalf("unexpected published path %s: %v", p, err)
	}
}

func piCompetingFiles(t *testing.T) (cwd, older string) {
	t.Helper()
	cwd = t.TempDir()
	bucket := t.TempDir()
	older = filepath.Join(bucket, "older.jsonl")
	piWrite(t, older, piFixture(cwd, piID))
	piWrite(t, filepath.Join(bucket, "newer.jsonl"), piFixture(cwd, piOtherID))
	return cwd, older
}

func TestPiExactOlderBinding(t *testing.T) {
	s := sandbox(t)
	a := piAdapter{s}
	cwd, older := piCompetingFiles(t)
	exe := "/bin/echo"
	t.Setenv("SESSION_MAP_PI", exe)
	id := run(t, s, "add", "local", "Pi older selection")
	if err := s.harnessCommand([]string{"pi", "bind", id, cwd, older}, io.Discard); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.bindings()
	if err != nil {
		t.Fatal(err)
	}
	b := bindings[id]
	if b.HarnessID != piID || b.Journal != older || !slices.Equal(b.Argv, []string{exe, "--session", older}) {
		t.Fatalf("not the selected file: %+v", b)
	}
	b.Argv[1] = "--continue"
	if err := a.verify(b); err == nil {
		t.Fatal("accepted altered resume argv")
	}
}

func TestPiExactFailureNeverCreatesOrChoosesAnother(t *testing.T) {
	a := piAdapter{}
	cwd, older := piCompetingFiles(t)
	valid := piFixture(cwd, piID)
	bucket := filepath.Dir(older)
	resume := func() error { _, err := a.launch("/bin/echo", cwd, older, piID); return err }
	if err := resume(); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{piID, piID[:8]} {
		if _, err := a.inspect(arg); err == nil {
			t.Fatal("accepted ID selector", arg)
		}
	}
	for _, text := range []string{"", `{"type":"title","title":"OMP only"}` + "\n" + valid, strings.Replace(valid, `"version":3`, `"version":99`, 1), strings.Replace(valid, piID, piOtherID, 1), strings.Replace(valid, cwd, bucket, 1), valid + "malformed\n", strings.Replace(valid, `"parentId":null`, `"parentId":"e59fd63c"`, 1)} {
		piWrite(t, older, text)
		if err := resume(); err == nil {
			t.Fatal("accepted changed, empty or malformed Pi selection")
		}
	}
	if err := os.Remove(older); err != nil {
		t.Fatal(err)
	}
	if err := resume(); err == nil {
		t.Fatal("missing exact file fell back to competitor")
	}
	piAbsent(t, older)
}

func piDataAdapter(t *testing.T) piAdapter {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	s, err := locations(filepath.Join(root, "map.json"))
	if err != nil {
		t.Fatal(err)
	}
	return piAdapter{s}
}

func TestPiTransferExactBytesAndRefusals(t *testing.T) {
	a := piDataAdapter(t)
	cwd := t.TempDir()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.jsonl")
	bundle := filepath.Join(dir, "transfer.bin")
	landed := filepath.Join(dir, "landed.jsonl")
	raw := strings.ReplaceAll(piFixture(cwd, piID), "\n", "\r\n")
	// A second image exceeds bufio.Scanner's default 64 KiB line limit.
	raw = strings.Replace(raw, piPNG, strings.Repeat(piPNG[:4], 18000), 1)
	piWrite(t, src, raw)
	pack := []string{"pack", src, bundle}
	unpack := []string{"unpack", bundle, piID, cwd, landed}
	lease, err := a.harnessLease("pi", piID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.transfer(pack, io.Discard); err == nil {
		t.Fatal("packed while selected session was leased")
	}
	piAbsent(t, bundle)
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.transfer(pack, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := a.transfer(pack, io.Discard); err == nil {
		t.Fatal("replaced existing bundle")
	}
	for _, change := range []struct {
		pos int
		v   string
	}{{2, piOtherID}, {3, dir}} {
		args := slices.Clone(unpack)
		args[change.pos] = change.v
		if err := a.transfer(args, io.Discard); err == nil {
			t.Fatal("accepted wrong selection", args)
		}
		piAbsent(t, landed)
	}
	if err := a.transfer(unpack, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(landed)
	if err != nil || string(data) != raw {
		t.Fatalf("embedded image / journal bytes changed: %v", err)
	}
	for _, path := range []string{bundle, landed} {
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != 0600 {
			t.Fatalf("unsafe output mode for %s", path)
		}
	}
	piWrite(t, landed, "do not replace")
	if err := a.transfer(unpack, io.Discard); err == nil {
		t.Fatal("replaced destination")
	}
	if data, err := os.ReadFile(landed); err != nil || string(data) != "do not replace" {
		t.Fatal("damaged existing destination")
	}
	damaged, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	token := bytes.Index(damaged, []byte("selected"))
	if token < 0 {
		t.Fatal("missing fixture content")
	}
	damaged[token] = 'X'
	if err := os.WriteFile(bundle, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	unpack[4] = filepath.Join(dir, "corrupt.jsonl")
	if err := a.transfer(unpack, io.Discard); err == nil {
		t.Fatal("published corrupt but valid JSON")
	}
	piAbsent(t, unpack[4])
}

func TestPiRefusesLinkedInputsAndDestinations(t *testing.T) {
	a := piDataAdapter(t)
	root := t.TempDir()
	outside := t.TempDir()
	cwd := t.TempDir()
	src := filepath.Join(outside, "data.jsonl")
	piWrite(t, src, piFixture(cwd, piID))
	link := filepath.Join(root, "linked")
	alias := filepath.Join(root, "alias.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{alias, filepath.Join(link, "data.jsonl"), link + "/../" + filepath.Base(root) + "/alias.jsonl"} {
		if _, err := a.inspect(p); err == nil {
			t.Fatal("followed input", p)
		}
	}
	bundle := filepath.Join(root, "transfer.bin")
	if err := a.transfer([]string{"pack", src, bundle}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{alias, filepath.Join(link, "new.jsonl")} {
		if err := a.transfer([]string{"unpack", bundle, piID, cwd, dest}, io.Discard); err == nil {
			t.Fatal("followed output", dest)
		}
	}
	piAbsent(t, filepath.Join(outside, "new.jsonl"))
}
