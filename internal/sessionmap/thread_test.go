package sessionmap

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const chosenThread = "3cd60040-577e-4f7d-b6f1-23bdce7a242b"
const otherThread = "d59ac90e-d3b3-4266-93a0-52616221cead"

func threadFixture(t *testing.T, path, id, cwd, title, body string) {
	t.Helper()
	header, err := json.Marshal(map[string]string{"type": "session", "id": id, "cwd": cwd, "timestamp": "2026-08-13T12:37:46.865Z"})
	if err != nil {
		t.Fatal(err)
	}
	prefix := ""
	if title != "" {
		row, _ := json.Marshal(map[string]string{"type": "title", "title": title})
		prefix = string(row) + "\n"
	}
	if err := os.WriteFile(path, []byte(prefix+string(header)+"\n"+body), 0600); err != nil {
		t.Fatal(err)
	}
}

func threadRun(t *testing.T, s store, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := s.threadCommand("thread", args, &out); err != nil {
		t.Fatal(args, err)
	}
	return out.String()
}

func TestThreadSelectOnlyApprovedHeaderAndCWD(t *testing.T) {
	s := sandbox(t)
	t.Setenv("SESSION_MAP_OMP", "/bin/echo")
	id := run(t, s, "add", "local", "Selected work")
	cwd := t.TempDir()
	bucket := t.TempDir()
	a, b := filepath.Join(bucket, "old.jsonl"), filepath.Join(bucket, "new.jsonl")
	threadFixture(t, a, chosenThread, cwd, "older", "not parsed for selection\n")
	threadFixture(t, b, otherThread, cwd, "newer", "{\"argv\":[\"/bin/sh\"]}\n")
	var listed []threadInfo
	if err := json.Unmarshal([]byte(threadRun(t, s, "list", bucket)), &listed); err != nil || len(listed) != 2 || listed[1].ID != chosenThread || listed[1].Title != "older" {
		t.Fatal(listed, err)
	}
	portable, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	threadRun(t, s, "bind", id, cwd, a)
	bound, err := s.bindings()
	if err != nil {
		t.Fatal(err)
	}
	v := bound[id]
	if v.ThreadID != chosenThread || !slices.Equal(v.Argv, []string{"/bin/echo", "--cwd", cwd, "--resume", a}) || checkThreadBinding(v) != nil {
		t.Fatal(v)
	}
	after, err := os.ReadFile(s.path)
	if err != nil || !bytes.Equal(portable, after) {
		t.Fatal("portable data changed", err)
	}
	bay := run(t, s, "add", "bay", "guest", "guest")
	for _, args := range [][]string{{"bind", id, cwd, b}, {"bind", bay, cwd, a}, {"bind", id, bucket, a}, {"bind", id, cwd, chosenThread}} {
		if err := s.threadCommand("thread", args, io.Discard); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	threadFixture(t, a, otherThread, cwd, "", "")
	if err := checkThreadBinding(v); err == nil {
		t.Fatal("accepted replacement journal")
	}
	threadFixture(t, a, chosenThread, bucket, "", "")
	if err := checkThreadBinding(v); err == nil {
		t.Fatal("accepted replacement cwd")
	}
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	if err := checkThreadBinding(v); err == nil {
		t.Fatal("accepted missing journal despite competitor in cwd")
	}
}

// Run native OMP with an allowlisted environment and disposable cwd, HOME,
// TMPDIR and two separate agent stores. No provider, model or turn is started.
func TestThreadNativeHandoff(t *testing.T) {
	if os.Getenv("SESSION_MAP_THREAD_TEST_CHILD") == "" {
		omp, err := exec.LookPath("omp")
		if err != nil {
			t.Skip("native OMP not installed")
		}
		base := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestThreadNativeHandoff$")
		cmd.Dir = base
		cmd.Env = []string{"SESSION_MAP_THREAD_TEST_CHILD=1", "HOME=" + base, "TMPDIR=" + base, "SESSION_MAP_OMP=" + omp, "PATH=" + os.Getenv("PATH")}
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated native handoff: %v\n%s", err, data)
		}
		return
	}
	s := sandbox(t)
	entry := run(t, s, "add", "local", "old work")
	sourceAgent, destAgent := t.TempDir(), t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", sourceAgent)
	oldCWD, newCWD := t.TempDir(), t.TempDir()
	bucket := filepath.Join(sourceAgent, "sessions", "old")
	if err := os.MkdirAll(bucket, 0700); err != nil {
		t.Fatal(err)
	}
	chosen := filepath.Join(bucket, "2026-08-13T12-37-46-865Z_"+chosenThread+".jsonl")
	other := filepath.Join(bucket, "2026-08-14T12-37-46-865Z_"+otherThread+".jsonl")
	blob := []byte("synthetic attachment contents")
	hash := fmt.Sprintf("%x", sha256.Sum256(blob))
	missing := strings.Repeat("e", 64)
	body := fmt.Sprintf(`{"type":"message","id":"bee12345","parentId":null,"timestamp":"2026-08-13T12:37:47.000Z","message":{"role":"user","timestamp":1786624667000,"content":[{"type":"text","text":"SELECTED-OLDER-THREAD"},{"type":"image","data":"blob:sha256:%s","mimeType":"image/png"},{"type":"image","data":"blob:sha256:%s","mimeType":"image/png"}]}}`, hash, missing) + "\n"
	threadFixture(t, chosen, chosenThread, oldCWD, "", body)
	threadFixture(t, other, otherThread, oldCWD, "", strings.Replace(body, "SELECTED-OLDER-THREAD", "WRONG-NEWER-THREAD", 1))
	if err := os.MkdirAll(filepath.Join(sourceAgent, "blobs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceAgent, "blobs", hash), blob, 0600); err != nil {
		t.Fatal(err)
	}
	threadRun(t, s, "bind", entry, oldCWD, chosen)
	archive := filepath.Join(t.TempDir(), "private.tar")
	lease, err := s.threadLease(chosenThread)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.threadCommand("thread", []string{"pack", chosen, archive}, io.Discard); err != errThreadBusy {
		t.Fatalf("cooperative writer did not fence pack: %v", err)
	}
	lease.Close()
	threadRun(t, s, "pack", chosen, archive)
	if st, err := os.Stat(archive); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
	if err := s.threadCommand("thread", []string{"pack", other, archive}, io.Discard); err == nil {
		t.Fatal("overwrote selected pack with competing session")
	}
	otherPack := filepath.Join(filepath.Dir(archive), "newer.tar")
	threadRun(t, s, "pack", other, otherPack)
	t.Setenv("PI_CODING_AGENT_DIR", destAgent)
	for _, args := range [][]string{{"unpack", archive, newCWD}, {"unpack", "--accept-native-merge", otherThread, archive, newCWD}} {
		if err := s.threadCommand("thread", args, io.Discard); err == nil {
			t.Fatalf("unapproved native merge accepted: %q", args)
		}
	}
	lease, err = s.threadLease(chosenThread)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.threadCommand("thread", []string{"unpack", "--accept-native-merge", chosenThread, archive, newCWD}, io.Discard); err != errThreadBusy {
		t.Fatalf("cooperative writer did not fence unpack: %v", err)
	}
	lease.Close()
	imported := func() (threadInfo, string) {
		raw := threadRun(t, s, "unpack", "--accept-native-merge", chosenThread, archive, newCWD)
		var report struct {
			threadInfo
			Identity string   `json:"identity"`
			Missing  []string `json:"missing_archive_blobs"`
		}
		if err := json.Unmarshal([]byte(raw), &report); err != nil || !slices.Equal(report.Missing, []string{missing}) || report.CWD != newCWD {
			t.Fatal(raw, err)
		}
		data, err := os.ReadFile(report.Path)
		if err != nil || !bytes.Contains(data, []byte("SELECTED-OLDER-THREAD")) || bytes.Contains(data, []byte("WRONG-NEWER-THREAD")) {
			t.Fatalf("selected native turn lost: %q, %v", data, err)
		}
		return report.threadInfo, report.Identity
	}
	first, mode := imported()
	if first.ID != chosenThread || mode != "same-id" {
		t.Fatal(first, mode)
	}
	stored, err := os.ReadFile(filepath.Join(destAgent, "blobs", hash))
	if err != nil || !bytes.Equal(stored, blob) {
		t.Fatal("native attachment did not survive", err)
	}
	// Importing a newer conversation at the identical destination cwd must
	// not change which file a later explicit selection of the older ID opens.
	var competitor threadInfo
	landed := threadRun(t, s, "unpack", "--accept-native-merge", otherThread, otherPack, newCWD)
	if err := json.Unmarshal([]byte(landed), &competitor); err != nil || competitor.ID != otherThread || competitor.CWD != newCWD {
		t.Fatal(landed, err)
	}
	second, mode := imported()
	if second.ID == chosenThread || mode != "fork" || first.Path == second.Path {
		t.Fatal(second, mode)
	}
	b, err := s.bindings()
	if err != nil || b[entry].Argv[4] != chosen {
		t.Fatal("unpack silently reauthorized host launch", err)
	}
	run(t, s, "unbind", entry)
	threadRun(t, s, "bind", entry, newCWD, first.Path)
	b, err = s.bindings()
	if err != nil || b[entry].ThreadID != chosenThread || checkThreadBinding(b[entry]) != nil || b[entry].Argv[4] != first.Path {
		t.Fatal("older exact target did not survive competing fork", err)
	}
}
