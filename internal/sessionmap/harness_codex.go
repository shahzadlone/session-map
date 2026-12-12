package sessionmap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shahzadlone/session-map/internal/nativecodex"
)

type codexAdapter struct{ store }

const codexLineLimit = 32 << 20 // inline images, compactions and model-visible item payloads
const codexFileLimit = 1 << 30

func codexPath(path string) (string, error) {
	if path == "" || slices.Contains(strings.Split(path, "/"), "..") {
		return "", errors.New("Codex requires an explicit path without '..'")
	}
	return filepath.Abs(path)
}
func codexName(path, id string) bool {
	name := filepath.Base(path)
	if len(name) < 28 {
		return false
	}
	_, err := time.Parse("2006-01-02T15-04-05", name[8:27])
	return nativecodex.Filename(name, id, err == nil)
}

// Reject ambiguous keys instead of accepting whichever of two JSON decoders
// happens to win. Exact-case keys only. Unknown metadata is preserved on disk.
func codexFields(raw []byte) (threadFields, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("invalid UTF-8 in Codex rollout")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("expected a Codex JSON object")
	}
	fields := threadFields{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, err
		}
		key, ok := k.(string)
		if !ok {
			return nil, errors.New("invalid Codex field")
		}
		if _, ok := fields[key]; ok {
			return nil, errors.New("duplicate Codex JSON field")
		}
		var v json.RawMessage
		if err = d.Decode(&v); err != nil {
			return nil, err
		}
		fields[key] = v
	}
	if _, err = d.Token(); err != nil {
		return nil, err
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, errors.New("trailing Codex JSON")
	}
	return fields, nil
}
func codexHeader(raw []byte, path string) (info threadInfo, paginated bool, err error) {
	row, err := codexFields(raw)
	if err != nil {
		return info, false, err
	}
	m, err := codexFields(row["payload"])
	if err != nil {
		return info, false, err
	}
	id, cwd := m.text("id"), m.text("cwd")
	mode := "legacy"
	if _, present := m["history_mode"]; present {
		mode = m.text("history_mode")
	}
	independent := m["attached_thread"] == nil || string(m["attached_thread"]) == "false"
	for _, k := range []string{"history_base", "forked_from_id", "parent_thread_id", "subagent_history_start_ordinal"} {
		if v := m[k]; v != nil && string(v) != "null" {
			independent = false
		}
	}
	if _, ok := m["session_id"]; ok && m.text("session_id") != id {
		independent = false
	}
	_, ts := time.Parse(time.RFC3339Nano, row.text("timestamp"))
	_, created := time.Parse(time.RFC3339Nano, m.text("timestamp"))
	required := ts == nil && created == nil && m.text("originator") != "" && m.text("cli_version") != ""
	if !nativecodex.Header(row.text("type"), id, cwd, mode, independent, required) || !codexName(path, id) || filepath.Clean(cwd) != cwd || strings.ContainsRune(cwd, 0) {
		return info, false, errors.New("expected a self-contained native Codex root rollout with a matching canonical UUID filename and absolute cwd")
	}
	if mode == "paginated" && string(row["ordinal"]) != "0" {
		return info, false, errors.New("paginated Codex root rollout must start at ordinal 0")
	}
	return threadInfo{ID: id, CWD: cwd, Path: path}, mode == "paginated", nil
}
func codexScanner(r io.Reader) *bufio.Scanner {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 32<<10), codexLineLimit)
	return s
}
func (codexAdapter) inspect(path string) (threadInfo, error) {
	var info threadInfo
	abs, err := codexPath(path)
	if err != nil {
		return info, err
	}
	f, err := openJournalFile(abs)
	if err != nil {
		return info, err
	}
	defer f.Close()
	scan := codexScanner(f)
	if !scan.Scan() {
		if err = scan.Err(); err != nil {
			return info, err
		}
		return info, errors.New("empty Codex journal")
	}
	info, _, err = codexHeader(scan.Bytes(), abs)
	return info, err
}
func codexHome() (string, error) {
	h := os.Getenv("CODEX_HOME")
	if h == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		h = filepath.Join(dir, ".codex")
	}
	if !filepath.IsAbs(h) || filepath.Clean(h) != h {
		return "", errors.New("Codex home must be canonical and absolute")
	}
	real, err := threadCWD(h)
	if err != nil {
		return "", err
	}
	if h != real {
		return "", errors.New("refusing a symlink in Codex home")
	}
	return h, nil
}
func codexRegistryHome(home string) (string, error) {
	reg := os.Getenv("CODEX_SQLITE_HOME")
	if reg == "" {
		return home, nil
	}
	if !filepath.IsAbs(reg) {
		return "", errors.New("CODEX_SQLITE_HOME must be absolute")
	}
	real, err := threadCWD(reg)
	if err != nil {
		return "", err
	}
	if real != reg {
		return "", errors.New("CODEX_SQLITE_HOME must be canonical")
	}
	return reg, nil
}
func codexOption(dir string) string { v, _ := json.Marshal(dir); return "sqlite_home=" + string(v) }
func (codexAdapter) launch(exe, cwd, path, id string) ([]string, error) {
	if !filepath.IsAbs(exe) || !filepath.IsAbs(cwd) || !filepath.IsAbs(path) || !codexName(path, id) {
		return nil, errors.New("invalid exact Codex launch target")
	}
	home, err := codexHome()
	if err != nil {
		return nil, err
	}
	reg, err := codexRegistryHome(home)
	if err != nil {
		return nil, err
	}
	return []string{exe, "resume", "--no-daemon", "--strict-config", "-c", codexOption(reg), "--cd", cwd, id}, nil
}

// Search filenames only, active AND archived. Include compressed and reverted
// siblings even when Codex would silently prefer the DB row or the newest one.
func codexCandidates(home, id, selected string) (count int, found bool, err error) {
	key := strings.ReplaceAll(id, "-", "")
	for _, tree := range []string{"sessions", "archived_sessions"} {
		root := filepath.Join(home, tree)
		st, e := os.Lstat(root)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			return 0, false, e
		}
		if !st.IsDir() {
			return 0, false, errors.New("refusing non-directory Codex session tree")
		}
		e = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasPrefix(name, "rollout-") || (!strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".jsonl.zst")) {
				return nil
			}
			if strings.Contains(strings.ReplaceAll(strings.ToLower(name), "-", ""), key) {
				count++
				found = found || path == selected
				if count > 1 {
					return fs.SkipAll
				}
			}
			return nil
		})
		if e != nil {
			return 0, false, e
		}
		if count > 1 {
			break
		}
	}
	return count, found, nil
}
func codexActive(home, path string) bool {
	rel, err := filepath.Rel(home, path)
	return err == nil && strings.HasPrefix(rel, "sessions/")
}
func (a codexAdapter) verify(b binding) error {
	if !b.local() || b.ThreadID != "" || b.Harness != "codex" || len(b.Argv) == 0 {
		return errors.New("invalid Codex local authorization")
	}
	info, err := a.inspect(b.Journal)
	if err != nil {
		return err
	}
	dir, err := threadCWD(b.Dir)
	if err != nil {
		return err
	}
	argv, err := a.launch(b.Argv[0], dir, b.Journal, b.HarnessID)
	if err != nil {
		return err
	}
	if !slices.Equal(b.Argv, argv) || dir != b.Dir || info.Path != b.Journal || info.ID != b.HarnessID || info.CWD != dir {
		return errors.New("approved Codex UUID, cwd, path or arguments changed")
	}
	home, err := codexHome()
	if err != nil {
		return err
	}
	reg, err := codexRegistryHome(home)
	if err != nil {
		return err
	}
	n, found, err := codexCandidates(home, info.ID, info.Path)
	if err != nil {
		return err
	}
	if !nativecodex.Lookup(codexActive(home, info.Path), n, found, 0, b.HarnessID, info.ID, b.Dir, info.CWD) {
		return errors.New("Codex requires the unique active rollout in this CODEX_HOME; check for archived, compressed or reverted copies")
	}
	f, err := openJournalFile(info.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := codexCopy(f, nil, info); err != nil {
		return err
	}
	if err = codexStartupPolicy(b.Argv[0], dir, reg); err != nil {
		return err
	}
	idx, err := codexIndex(reg, info)
	if err != nil {
		return err
	}
	if !nativecodex.Lookup(codexActive(home, info.Path), n, found, idx, b.HarnessID, info.ID, b.Dir, info.CWD) {
		return fmt.Errorf("Codex registry does not select this exact active rollout and checkout for %s", info.ID)
	}
	return nil
}
