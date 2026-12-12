package sessionmap

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestPresenterRejectsImplicitTargets(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "work")
	for _, args := range [][]string{
		{"pin", id, "herdr", "relative.sock", "w1:p1"},
		{"pin", id, "herdr", "/abs", "--current"},
		{"pin", id, "rex", "/abs", "recent", "1"},
		{"focus", id},
	} {
		if err := s.presenterCommand(args, io.Discard); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
}

// Real-server tests are opt-in. A fresh HOME, XDG dirs and socket endpoints
// are mandatory even when the caller is running these tests from inside a mux.
type presenterLab struct {
	s            store
	dir, bin, id string
}

func newPresenterLab(t *testing.T, provider string) presenterLab {
	t.Helper()
	binary := os.Getenv("SESSION_MAP_TEST_" + strings.ToUpper(provider))
	if binary == "" {
		t.Skip("set SESSION_MAP_TEST_" + strings.ToUpper(provider) + " to an absolute test binary")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("test binary must be absolute")
	}
	dir, err := os.MkdirTemp("/tmp", "sm-mux-") // bounded sockaddr_un path length
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "XDG_STATE_HOME"} {
		d := filepath.Join(dir, v)
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(v, d)
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "REX_") || strings.HasPrefix(k, "HERDR_") {
			t.Setenv(k, "")
		}
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	bin := filepath.Join(dir, provider)
	if err := os.Symlink(binary, bin); err != nil {
		t.Fatal(err)
	}
	s, err := locations(filepath.Join(dir, "map.json"))
	if err != nil {
		t.Fatal(err)
	}
	run(t, s, "init")
	return presenterLab{s, dir, bin, run(t, s, "add", "local", "workspace")}
}

func (l presenterLab) start(t *testing.T, socket string, args ...string) func() {
	t.Helper()
	cmd := l.cmd(args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	log, err := os.CreateTemp(l.dir, "server-log-")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stderr, cmd.Stdout = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
	})
	t.Cleanup(stop)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := os.Stat(socket); err == nil && st.Mode()&os.ModeSocket != 0 {
			return stop
		}
		time.Sleep(10 * time.Millisecond)
	}
	msg, _ := os.ReadFile(log.Name())
	t.Fatalf("test socket did not appear: %s", msg)
	return nil
}

func (l presenterLab) cmd(args ...string) *exec.Cmd {
	cmd := exec.Command(l.bin, args...)
	cmd.Dir = l.dir
	cmd.Env = []string{"SHELL=/bin/sh", "TERM=xterm-256color", "LANG=C.UTF-8"}
	for _, v := range []string{"HOME", "PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		cmd.Env = append(cmd.Env, v+"="+os.Getenv(v))
	}
	return cmd
}

func (l presenterLab) cli(t *testing.T, dst any, args ...string) {
	t.Helper()
	out, err := l.cmd(args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s", args, err, out)
	}
	if dst != nil {
		if err := json.Unmarshal(out, dst); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

func (l presenterLab) act(t *testing.T, action string, extra ...string) presenterObservation {
	t.Helper()
	var b bytes.Buffer
	err := l.s.presenterCommand(append([]string{action, l.id}, extra...), &b)
	if err != nil {
		t.Fatal(err)
	}
	var o presenterObservation
	if err := json.Unmarshal(b.Bytes(), &o); err != nil || !o.Verified {
		t.Fatalf("unverified observation: %s", &b)
	}
	if _, err := time.Parse(time.RFC3339Nano, o.ObservedAt); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestPresenterLiveHerdr(t *testing.T) {
	l := newPresenterLab(t, "herdr")
	create := func(session string) (socket, pane string) {
		socket = filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "herdr", "sessions", session, "herdr.sock")
		l.start(t, socket, "--session", session, "server")
		var w struct {
			Result struct {
				Root struct {
					ID string `json:"pane_id"`
				} `json:"root_pane"`
			}
		}
		l.cli(t, &w, "--session", session, "workspace", "create", "--cwd", l.dir)
		pane = w.Result.Root.ID
		l.cli(t, nil, "--session", session, "pane", "split", "--pane", pane, "--direction", "right", "--cwd", l.dir, "--focus")
		return
	}
	socket, pane := create("one")
	endpoint := filepath.Join(l.dir, "pinned.sock")
	if err := os.Symlink(socket, endpoint); err != nil {
		t.Fatal(err)
	}
	o := l.act(t, "pin", "herdr", endpoint, pane)
	if o.Focused == nil || *o.Focused || o.Target != pane || o.Activity != "unknown" {
		t.Fatalf("pin did not leave background shell untouched: %+v", o)
	}
	// A failed explicit replacement must neither overwrite nor revoke the
	// previously verified pin. Only a live observation can authorize a write.
	if err := l.s.presenterCommand([]string{"pin", l.id, "herdr", filepath.Join(l.dir, "offline.sock"), "w2:p2"}, io.Discard); err == nil {
		t.Fatal("pinned unreachable replacement")
	}
	if kept := l.act(t, "inspect"); kept.Target != pane || kept.Focused == nil || *kept.Focused {
		t.Fatalf("failed replacement altered the verified pin: %+v", kept)
	}
	portable, err := os.ReadFile(l.s.path)
	if err != nil || bytes.Contains(portable, []byte(endpoint)) || bytes.Contains(portable, []byte(pane)) {
		t.Fatal("presenter leaked into portable map", err)
	}
	copyMap := store{filepath.Join(l.dir, "copy.json"), l.s.private}
	if err := os.WriteFile(copyMap.path, portable, 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyMap.presenterCommand([]string{"focus", l.id}, io.Discard); err == nil {
		t.Fatal("portable copy inherited focus authority")
	}
	// Rebinding can change only private data: both the stable map entry and
	// the formerly correct pane still exist. Neither is sufficient to focus.
	for _, kind := range []string{"local", "container"} {
		t.Run(kind+" binding changes", func(t *testing.T) {
			target := l
			target.id = run(t, l.s, "add", kind, kind+" route")
			pin := func() { target.act(t, "pin", "herdr", endpoint, pane) }
			assertStale := func() {
				t.Helper()
				for _, op := range []string{"inspect", "focus"} {
					var out bytes.Buffer
					err := l.s.presenterCommand([]string{op, target.id}, &out)
					if err == nil || !strings.Contains(err.Error(), "machine binding changed") {
						t.Fatalf("%s accepted changed binding: %v", op, err)
					}
					if op == "inspect" && !strings.Contains(out.String(), `"verified":false`) {
						t.Fatalf("reported stale target as live: %s", &out)
					}
				}
			}
			pin() // unbound; does not need an authorized launch
			b, err := l.s.bindings()
			if err != nil {
				t.Fatal(err)
			}
			saveApproval := func(a binding) {
				t.Helper()
				b[target.id] = a
				if err := savePrivate(l.s.bindingsPath(), b); err != nil {
					t.Fatal(err)
				}
			}
			var a binding
			if kind == "local" {
				a = binding{Dir: l.dir, Argv: []string{"/bin/echo"}, ThreadID: "first"}
			} else {
				a.Container = &containerApproval{
					Client: podmanClient{Path: "/usr/bin/podman", FileID: "fixture", Home: l.dir, Config: l.dir, Data: l.dir, Run: l.dir, Hooks: filepath.Join(l.dir, "empty-hooks")},
					ID:     strings.Repeat("a", 64), Volume: "data", Destination: "/work", Identity: strings.Repeat("b", 64),
					VolumeDir: podmanDirectory{Path: filepath.Join(l.dir, "volume"), FileID: "volume-inode"},
					LayerDir:  podmanDirectory{Path: filepath.Join(l.dir, "layer"), FileID: "layer-inode"},
				}
			}
			saveApproval(a)
			assertStale()
			pin()
			if kind == "local" {
				a.ThreadID = "second"
			} else {
				a.Container.ID = strings.Repeat("c", 64)
			}
			saveApproval(a)
			assertStale()
			// Inspecting or trying to focus a stale pin must not affect the pane.
			if o := l.act(t, "inspect"); o.Focused == nil || *o.Focused {
				t.Fatalf("stale pin moved focus: %+v", o)
			}
		})
	}
	// A pane number and the correct peer are still insufficient if the
	// persisted independent terminal identity is no longer the one observed.
	var stale presenterPin
	if err := readJSON(l.s.presenterPath(l.id), &stale, true); err != nil {
		t.Fatal(err)
	}
	stale.Terminal += "0"
	if err := savePrivate(l.s.presenterPath(l.id), stale); err != nil {
		t.Fatal(err)
	}
	if err := l.s.presenterCommand([]string{"focus", l.id}, io.Discard); err == nil || !strings.Contains(err.Error(), "terminal identity changed") {
		t.Fatalf("stale terminal accepted: %v", err)
	}
	if o := l.act(t, "pin", "herdr", endpoint, pane); o.Focused == nil || *o.Focused {
		t.Fatal("stale terminal pin changed focus")
	}
	run(t, l.s, "rename", l.id, "renamed")
	l.act(t, "focus")
	o = l.act(t, "inspect")
	if o.Focused == nil || !*o.Focused || o.Source != "herdr.pane" {
		t.Fatalf("not focused: %+v", o)
	}
	other, reused := create("two")
	if reused != pane {
		t.Fatal("expected identical public pane IDs on the two servers")
	}
	if err := os.Remove(endpoint); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, endpoint); err != nil {
		t.Fatal(err)
	}
	if err := l.s.presenterCommand([]string{"focus", l.id}, io.Discard); err == nil {
		t.Fatal("focused recycled pane ID on a different server")
	}
	var r struct{ Result struct{ Pane herdrPane } }
	l.cli(t, &r, "--session", "two", "pane", "get", reused)
	if r.Result.Pane.Focused == nil || *r.Result.Pane.Focused {
		t.Fatal("wrong server focus changed")
	}
	var b bytes.Buffer
	if err := l.s.presenterCommand([]string{"inspect", l.id}, &b); err == nil || !strings.Contains(b.String(), `"verified":false`) {
		t.Fatalf("stale inspection: %s, %v", &b, err)
	}
	if err := l.s.presenterCommand([]string{"unpin", l.id}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := l.s.presenterCommand([]string{"inspect", l.id}, io.Discard); err == nil {
		t.Fatal("unpin retained authority")
	}
}

func TestPresenterLiveRex(t *testing.T) {
	l := newPresenterLab(t, "rex")
	socket := filepath.Join(l.dir, "rex.sock")
	endpoint := "unix://" + socket
	serverArgs := []string{"server", "run", "--listen", endpoint, "--state-dir", filepath.Join(l.dir, "rex-state"), "--no-fs"}
	stop := l.start(t, socket, serverArgs...)
	cli := func(dst any, args ...string) {
		t.Helper()
		l.cli(t, dst, append([]string{"-S", endpoint, "--autostart=false"}, args...)...)
	}
	var newSession struct {
		Session string `json:"session_id"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	cli(&newSession, "new", "--cwd", l.dir, "--json")
	session, block := newSession.Session, newSession.Windows[0].Blocks[0]
	var split struct {
		Blocks []string `json:"block_ids"`
	}
	cli(&split, "split", "-s", session, "-b", block, "--cwd", l.dir, "--json")
	focused := func() string {
		var view struct {
			Windows []struct {
				Focus string `json:"focused_block_id"`
			}
		}
		cli(&view, "api", "call", "session.view", `{"session_id":"`+session+`"}`)
		return view.Windows[0].Focus
	}
	l.act(t, "pin", "rex", socket, session, block)
	o := l.act(t, "inspect")
	if o.Source != "rex.session.describe_block" || o.Activity != "unknown" || focused() != split.Blocks[0] {
		t.Fatalf("pin/inspect changed focus or invented activity: %+v", o)
	}
	l.act(t, "focus")
	if focused() != block {
		t.Fatal("expected pinned block to receive focus")
	}
	cli(nil, "block", "focus", "-s", session, split.Blocks[0])
	// Rex restores the same session/block UUIDs. Only the instance has changed.
	stop()
	l.start(t, socket, serverArgs...)
	if err := l.s.presenterCommand([]string{"focus", l.id}, io.Discard); err == nil || focused() != split.Blocks[0] {
		t.Fatal("wrong Rex server allowed focus")
	}
	cli(&newSession, "new", "--cwd", l.dir, "--json")
	if err := l.s.presenterCommand([]string{"pin", l.id, "rex", socket, newSession.Session, block}, io.Discard); err == nil {
		t.Fatal("accepted block in wrong session")
	}
	l.act(t, "pin", "rex", socket, session, block)
	cli(nil, "api", "call", "session.detach_block", `{"session_id":"`+session+`","block_id":"`+block+`"}`)
	var observed bytes.Buffer
	if err := l.s.presenterCommand([]string{"inspect", l.id}, &observed); err == nil || !strings.Contains(observed.String(), `"verified":false`) {
		t.Fatalf("detached block still reported as placed: %s, %v", &observed, err)
	}
	if err := l.s.presenterCommand([]string{"focus", l.id}, io.Discard); err == nil || focused() != split.Blocks[0] {
		t.Fatal("detached Rex block retained focus authority")
	}
}
