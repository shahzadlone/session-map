package sessionmap

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/shahzadlone/session-map/internal/nativecodex"
)

type codexReply struct{ buf bytes.Buffer }

func (w *codexReply) Write(p []byte) (int, error) {
	if len(p) > 65536-w.buf.Len() {
		return 0, errors.New("oversized Codex lookup response")
	}
	return w.buf.Write(p)
}
func (w *codexReply) Bytes() []byte  { return w.buf.Bytes() }
func (w *codexReply) String() string { return w.buf.String() }

// This is the upstream early config-only path, NOT a running app-server.
// Global policy can override even a CLI sqlite_home. Do not assume that
// reading the default DB is sufficient, and never probe with thread/resume.
func codexStartupPolicy(exe, cwd, reg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "app-server", "--strict-config", "-c", codexOption(reg), "--print-startup-config")
	cmd.Dir = cwd
	uid, gid := os.Getuid(), os.Getgid()
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET | syscall.CLONE_NEWPID, UidMappings: []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}}, GidMappings: []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}}, GidMappingsEnableSetgroups: false}
	cmd.WaitDelay = 200 * time.Millisecond
	var out codexReply
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("cannot verify Codex policy offline (requires 0.174.0 and unprivileged Linux user/network namespaces): %w", err)
	}
	var v struct {
		Version string `json:"appServerVersion"`
		Config  struct {
			Requirements json.RawMessage `json:"requirements"`
		} `json:"configRequirements"`
	}
	if json.Unmarshal(out.Bytes(), &v) != nil || !nativecodex.Eligible(v.Version, string(v.Config.Requirements)) {
		return errors.New("exact resume currently requires unmanaged Codex CLI 0.174.0; managed or unknown registry policy refused")
	}
	return nil
}

// For the tested Codex release this is the first lookup on a fresh embedded
// server. Compare inside SQLite: only a decision, not other rows, leaves it.
// No shell, .sqliterc, extension, user program, or writable connection.
func codexIndex(reg string, info threadInfo) (int, error) {
	query := "SELECT CASE WHEN rollout_path=" + sqlCodexText(info.Path) + " AND cwd=" + sqlCodexText(info.CWD) + " AND archived=0 THEN 1 ELSE 2 END FROM threads WHERE id=" + sqlCodexText(info.ID) + " LIMIT 2;"
	return codexDecision(filepath.Join(reg, "state_5.sqlite"), query)
}

func sqlCodexText(text string) string {
	return "CAST(X'" + hex.EncodeToString([]byte(text)) + "' AS TEXT)"
}

func codexDecision(path, query string) (int, error) {
	exists := false
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		st, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if !st.Mode().IsRegular() {
			return 0, errors.New("Codex registry must consist of regular non-symlink files")
		}
		if suffix == "" {
			exists = true
		} else if !exists {
			return 0, errors.New("orphan Codex SQLite sidecar")
		}
	}
	if !exists {
		return 0, nil
	}
	sql := "PRAGMA trusted_schema=OFF; " + query
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-batch", "-init", "/dev/null", "-safe", "-nofollow", "-readonly", path, sql)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	var out codexReply
	cmd.Stdout = &out
	cmd.WaitDelay = 200 * time.Millisecond
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("cannot verify Codex registry with read-only /usr/bin/sqlite3: %w", err)
	}
	switch out.String() {
	case "":
		return 0, nil
	case "1\n":
		return 1, nil
	case "2\n":
		return 2, nil
	default:
		return 0, errors.New("ambiguous Codex registry response")
	}
}
