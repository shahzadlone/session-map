package sessionmap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexTestID = "0192789a-22f5-7f94-857b-be749f408702"
const codexTestName = "rollout-2025-03-21T12-35-02-" + codexTestID + ".jsonl"
const codexPriorUser = "previously recorded user canary"
const codexPriorReply = "previously recorded assistant reply"

func codexFixture(t *testing.T, cwd string, paged bool) []byte {
	t.Helper()
	const ts = "2025-03-21T12:35:02Z"
	meta := map[string]any{"id": codexTestID, "cwd": cwd, "timestamp": ts, "originator": "codex", "cli_version": "0.174.0", "source": "cli", "model_provider": "offline"}
	if paged {
		meta["history_mode"] = "paginated"
	}
	rows := []struct {
		kind    string
		payload any
	}{
		{"session_meta", meta},
		{"event_msg", map[string]any{"type": "task_started", "turn_id": "0192789a-22f5-7f94-857b-be749f408710"}},
		{"response_item", map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": codexPriorUser}}}},
		{"event_msg", map[string]any{"type": "user_message", "message": codexPriorUser, "local_images": []string{}, "text_elements": []string{}}},
		{"response_item", map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": codexPriorReply}}}},
		{"event_msg", map[string]any{"type": "agent_message", "message": codexPriorReply}},
		{"event_msg", map[string]any{"type": "item_completed", "thread_id": codexTestID, "turn_id": "0192789a-22f5-7f94-857b-be749f408710", "item": map[string]any{"type": "UserMessage", "id": "user-1", "content": []map[string]string{{"type": "text", "text": codexPriorUser}}}}},
		{"event_msg", map[string]any{"type": "item_completed", "thread_id": codexTestID, "turn_id": "0192789a-22f5-7f94-857b-be749f408710", "item": map[string]any{"type": "AgentMessage", "id": "agent-1", "content": []map[string]string{{"type": "Text", "text": codexPriorReply}}}}},
		{"event_msg", map[string]any{"type": "task_complete", "turn_id": "0192789a-22f5-7f94-857b-be749f408710", "last_agent_message": codexPriorReply}},
	}
	var b bytes.Buffer
	for i, r := range rows {
		line := map[string]any{"timestamp": ts, "type": r.kind, "payload": r.payload}
		if paged {
			line["ordinal"] = i
		}
		if err := json.NewEncoder(&b).Encode(line); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}
func codexFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCodexDataOnlyTransfer(t *testing.T) {
	for _, paged := range []bool{false, true} {
		t.Run(fmt.Sprint("paginated=", paged), func(t *testing.T) {
			a := codexAdapter{sandbox(t)}
			home, cwd, stage := t.TempDir(), t.TempDir(), t.TempDir()
			t.Setenv("CODEX_HOME", home)
			t.Setenv("CODEX_SQLITE_HOME", "")
			t.Setenv("SESSION_MAP_CODEX", "/no-program-may-run-on-transfer")
			source := filepath.Join(stage, "archived_sessions", codexTestName)
			data := codexFixture(t, cwd, paged)
			codexFile(t, source, data)
			codexFile(t, filepath.Join(stage, "auth.json"), []byte("DO-NOT-INCLUDE-SIBLINGS"))
			bundle := filepath.Join(stage, "copy.codex-pack")
			dest := filepath.Join(home, "sessions", "2025", "03", "21", codexTestName)
			if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
				t.Fatal(err)
			}
			pack := []string{"pack", source, bundle}
			if err := a.transfer(pack, io.Discard); err != nil {
				t.Fatal(err)
			}
			if err := a.transfer(pack, io.Discard); err == nil {
				t.Fatal("replaced prior bundle")
			}
			unpack := []string{"unpack", codexTestID, bundle, cwd, dest}
			bad := append([]string(nil), unpack...)
			bad[3] = t.TempDir()
			if err := a.transfer(bad, io.Discard); err == nil {
				t.Fatal("redirected checkout")
			}
			raw, err := os.ReadFile(bundle)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("DO-NOT-INCLUDE-SIBLINGS")) {
				t.Fatal("exported adjacent profile")
			}
			corrupt := bytes.Replace(raw, []byte(codexPriorReply), []byte("replaced conversation......"), 1)
			bad[2], bad[3] = filepath.Join(stage, "corrupt.codex-pack"), cwd
			codexFile(t, bad[2], corrupt)
			if err := a.transfer(bad, io.Discard); err == nil {
				t.Fatal("accepted changed transcript")
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				t.Fatal("failed import published destination")
			}
			if err := a.transfer(unpack, io.Discard); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(dest)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal("native rollout bytes changed", err)
			}
			if err := a.transfer(unpack, io.Discard); err == nil {
				t.Fatal("import merged with existing UUID")
			}
			bindings, err := a.bindings()
			if err != nil || len(bindings) != 0 {
				t.Fatal("transfer enrolled a launch", err)
			}
		})
	}
}

func TestCodexRefusesAmbiguousOrSubstituted(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_SQLITE_HOME", "")
	a := codexAdapter{}
	path := filepath.Join(home, "sessions", "2025", "03", "21", codexTestName)
	data := codexFixture(t, cwd, false)
	codexFile(t, path, data)
	argv, err := a.launch("/never-run", cwd, path, codexTestID)
	if err != nil {
		t.Fatal(err)
	}
	b := binding{Harness: "codex", HarnessID: codexTestID, Journal: path, Argv: argv, Dir: cwd}
	dup := filepath.Join(home, "archived_sessions", strings.TrimSuffix(codexTestName, ".jsonl")+"_0192789a-22f5-7f94-857b-be749f408703.jsonl.zst")
	codexFile(t, dup, []byte("opaque"))
	if err := a.verify(b); err == nil || !strings.Contains(err.Error(), "unique active") {
		t.Fatalf("wanted competing archive refusal, got %v", err)
	}
	if err = os.Remove(dup); err != nil {
		t.Fatal(err)
	}
	changed := b
	changed.Argv = append([]string(nil), b.Argv...)
	changed.Argv[len(argv)-1] = "--last"
	if err := a.verify(changed); err == nil || !strings.Contains(err.Error(), "arguments changed") {
		t.Fatal("accepted unapproved argv", err)
	}
	for _, bad := range [][]byte{bytes.Replace(data, []byte(codexTestID), []byte("0192789a-22f5-7f94-857b-be749f408704"), 1), bytes.Replace(data, []byte(`"originator":`), []byte(`"history_base":{"rollout_id":"other"},"originator":`), 1), bytes.Replace(data, []byte(`"id":`), []byte(`"id":"ambiguous","id":`), 1)} {
		codexFile(t, path, bad)
		if _, err := a.inspect(path); err == nil {
			t.Fatal("accepted substituted or dependent rollout")
		}
	}
	codexFile(t, path, append(data, []byte("{truncated")...))
	if err := a.verify(b); err == nil {
		t.Fatal("accepted truncated rollout")
	}
}

func TestCodexRejectsPaginatedPreviewWithoutTurnItems(t *testing.T) {
	a := codexAdapter{sandbox(t)}
	src := filepath.Join(t.TempDir(), codexTestName)
	data := bytes.ReplaceAll(codexFixture(t, t.TempDir(), true), []byte(`"type":"item_completed"`), []byte(`"type":"item_started"`))
	codexFile(t, src, data)
	dest := src + ".codex-pack"
	if err := a.transfer([]string{"pack", src, dest}, io.Discard); err == nil || !strings.Contains(err.Error(), "not a preview") {
		t.Fatalf("accepted native preview as a saved transcript: %v", err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("published a bundle without prior thread items")
	}
}

func TestCodexIndexSelectsExactPath(t *testing.T) {
	const sqlite = "/usr/bin/sqlite3"
	if _, err := os.Stat(sqlite); err != nil {
		t.Skip("SQLite CLI unavailable")
	}
	home := t.TempDir()
	p := filepath.Join(home, "state_5.sqlite")
	info := threadInfo{ID: codexTestID, CWD: "/checkout", Path: "/selected"}
	cmd := exec.Command(sqlite, "-batch", "-init", "/dev/null", p, `CREATE TABLE threads(id TEXT, rollout_path TEXT,cwd TEXT,archived INTEGER); INSERT INTO threads VALUES('`+info.ID+`','/other','/checkout',0);`)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if n, err := codexIndex(home, info); err != nil || n != 2 {
		t.Fatalf("conflicting SQLite path %d %v", n, err)
	}
	info.Path = "/other"
	if n, err := codexIndex(home, info); err != nil || n != 1 {
		t.Fatalf("matching SQLite path %d %v", n, err)
	}
}

// Explicit opt-in only. Re-exec the test with a clean environment inside a
// disconnected namespace before any native command. No credentials or prompts.
func TestCodexNativeReadback(t *testing.T) {
	exe := os.Getenv("SESSION_MAP_TEST_CODEX")
	if exe == "" {
		t.Skip("set SESSION_MAP_TEST_CODEX to an absolute Codex 0.174.0 executable")
	}
	if os.Getenv("SMAP_CODEX_TEST_CHILD") == "" {
		base := t.TempDir()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/unshare", "-Un", "--map-current-user", self, "-test.run=^TestCodexNativeReadback$")
		cmd.Dir = base
		cmd.Env = []string{"HOME=" + base, "TMPDIR=" + base, "CODEX_HOME=" + filepath.Join(base, "codex"), "PATH=/usr/bin:/bin", "LANG=C.UTF-8", "SESSION_MAP_TEST_CODEX=" + exe, "SMAP_CODEX_TEST_CHILD=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated native readback: %v\n%s", err, out)
		}
		return
	}
	a := codexAdapter{sandbox(t)}
	cwd, work := t.TempDir(), t.TempDir()
	home := os.Getenv("CODEX_HOME")
	codexFile(t, filepath.Join(home, "config.toml"), []byte(`model="offline-model"
model_provider="offline"
check_for_update_on_startup=false
[model_providers.offline]
name="Offline"
base_url="http://127.0.0.1:1/v1"
wire_api="responses"
requires_openai_auth=false
`))
	for _, paged := range []bool{false, true} {
		id := codexTestID
		if paged {
			id = "0192789a-22f5-7f94-857b-be749f408703"
		}
		name := strings.Replace(codexTestName, codexTestID, id, 1)
		src := filepath.Join(work, name)
		dest := filepath.Join(home, "sessions", "2025", "03", "21", name)
		data := bytes.ReplaceAll(codexFixture(t, cwd, paged), []byte(codexTestID), []byte(id))
		codexFile(t, src, data)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		bundle := src + ".codex-pack"
		if err := a.transfer([]string{"pack", src, bundle}, io.Discard); err != nil {
			t.Fatal(err)
		}
		if err := a.transfer([]string{"unpack", id, bundle, cwd, dest}, io.Discard); err != nil {
			t.Fatal(err)
		}
		argv, err := a.launch(exe, cwd, dest, id)
		if err != nil {
			t.Fatal(err)
		}
		b := binding{Argv: argv, Dir: cwd, Harness: "codex", HarnessID: id, Journal: dest}
		if err = a.verify(b); err != nil {
			t.Fatalf("preflight before native lookup: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		func() {
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "app-server", "--stdio")
			cmd.Dir = cwd
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() }()
			scanner := bufio.NewScanner(stdout)
			scanner.Buffer(make([]byte, 8192), 1<<20)
			rpc := func(req string, want int) json.RawMessage {
				t.Helper()
				if _, err := fmt.Fprintln(stdin, req); err != nil {
					t.Fatal(err)
				}
				for scanner.Scan() {
					var r struct {
						ID     int
						Result json.RawMessage
						Error  json.RawMessage
					}
					if json.Unmarshal(scanner.Bytes(), &r) != nil {
						t.Fatal("invalid native reply")
					}
					if r.ID == want {
						if r.Error != nil {
							t.Fatalf("native RPC error: %s", r.Error)
						}
						return r.Result
					}
				}
				t.Fatal("Codex returned no RPC result", scanner.Err())
				return nil
			}
			rpc(`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"session-map","version":"1"}}}`, 1)
			fmt.Fprintln(stdin, `{"method":"initialized"}`)
			res := rpc(fmt.Sprintf(`{"id":2,"method":"thread/resume","params":{"threadId":%q,"excludeTurns":%t}}`, id, paged), 2)
			var reply struct {
				Thread struct {
					ID, Path, CWD string
					Turns         json.RawMessage
				}
			}
			if err := json.Unmarshal(res, &reply); err != nil {
				t.Fatal(err)
			}
			items := reply.Thread.Turns
			if paged {
				items = rpc(fmt.Sprintf(`{"id":3,"method":"thread/items/list","params":{"threadId":%q}}`, id), 3)
			}
			if reply.Thread.ID != id || reply.Thread.Path != dest || reply.Thread.CWD != cwd || !bytes.Contains(items, []byte(codexPriorUser)) || !bytes.Contains(items, []byte(codexPriorReply)) {
				t.Fatalf("native Codex did not read expected prior conversation (paginated=%v): %s; items: %s", paged, res, items)
			}
		}()
	}
}
