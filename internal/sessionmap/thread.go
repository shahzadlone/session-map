package sessionmap

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

const threadUsage = `session-map thread list SESSION_DIR
session-map thread bind ENTRY CWD SESSION.jsonl
session-map thread pack SESSION.jsonl NEW.tar
session-map thread unpack --accept-native-merge UUID ARCHIVE.tar NEW_CWD

Bind is a LOCAL UNCONFINED launch approval. Unpack only imports data: native OMP
can replace prefix copies of that UUID across its profile, or create a fork.
Review its result, then bind explicitly. See docs/thread.md.`

var threadUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type threadInfo struct {
	ID    string `json:"id"`
	CWD   string `json:"cwd"`
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
}

func threadFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && !st.Mode().IsRegular() {
		err = fmt.Errorf("not a regular file: %q", path)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Match native JSON keys exactly; Go struct decoding also accepts case variants,
// which could make us approve a different ID/cwd than OMP reads.
type threadFields map[string]json.RawMessage

func (f threadFields) text(key string) string {
	var s string
	_ = json.Unmarshal(f[key], &s)
	return s
}

// OMP allows a fixed-width title slot before its header. Never walk the
// message tree, look for prompts, or take cwd/argv from a transcript body.
func readThreadHeader(path string) (threadInfo, error) {
	var info threadInfo
	if filepath.Ext(path) != ".jsonl" {
		return info, errors.New("expected an exact OMP .jsonl file, not an ID or prefix")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return info, err
	}
	f, err := threadFile(abs)
	if err != nil {
		return info, err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for n := 0; n < 2 && scan.Scan(); n++ {
		var row threadFields
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			break
		}
		kind := row.text("type")
		if n == 0 && kind == "title" {
			info.Title = row.text("title")
			continue
		}
		id, cwd := row.text("id"), row.text("cwd")
		if kind == "session" && threadUUID.MatchString(id) && filepath.IsAbs(cwd) {
			info.ID, info.CWD, info.Path = id, cwd, abs
			return info, nil
		}
		break
	}
	if err := scan.Err(); err != nil {
		return info, fmt.Errorf("reading OMP header %q: %w", path, err)
	}
	return info, fmt.Errorf("expected an OMP session header with an exact UUID and absolute cwd in %q", path)
}

func threadCWD(path string) (string, error) {
	if path == "" {
		return "", errors.New("explicit checkout directory required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", fmt.Errorf("expected a directory: %q", path)
	}
	return dir, nil
}

func threadOMP() (string, error) {
	name := os.Getenv("SESSION_MAP_OMP")
	if name == "" {
		name = "omp"
	} else if !filepath.IsAbs(name) {
		return "", errors.New("SESSION_MAP_OMP must be an absolute executable path")
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("OMP executable must have a trusted absolute path")
	}
	return p, nil
}

func checkThreadBinding(b binding) error {
	if !b.local() || len(b.Argv) != 5 || !filepath.IsAbs(b.Argv[0]) || b.Argv[1] != "--cwd" || b.Argv[2] != b.Dir || b.Argv[3] != "--resume" || !filepath.IsAbs(b.Argv[4]) || !threadUUID.MatchString(b.ThreadID) {
		return errors.New("invalid exact OMP resume authorization")
	}
	h, err := readThreadHeader(b.Argv[4])
	if err != nil {
		return err
	}
	if h.ID != b.ThreadID {
		return errors.New("OMP journal now names a different conversation; refusing resume")
	}
	dir, err := threadCWD(b.Dir)
	if err != nil || dir != b.Dir || h.CWD != dir {
		return errors.New("OMP header cwd no longer matches the approved checkout; use thread pack and unpack to relocate it")
	}
	return nil
}

func (s store) threadCommand(cmd string, args []string, out io.Writer) error {
	if cmd != "thread" || len(args) == 0 {
		return errors.New(threadUsage)
	}
	switch args[0] {
	case "help", "--help":
		if len(args) == 1 {
			_, err := fmt.Fprintln(out, threadUsage)
			return err
		}
	case "list":
		if len(args) == 2 {
			dirs, err := os.ReadDir(args[1])
			if err != nil {
				return err
			}
			items := []threadInfo{}
			for _, d := range dirs {
				if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".jsonl") {
					continue
				}
				h, err := readThreadHeader(filepath.Join(args[1], d.Name()))
				if err != nil {
					return err
				}
				items = append(items, h)
			}
			return json.NewEncoder(out).Encode(items)
		}
	case "bind":
		if len(args) == 4 {
			return s.locked(func() error { return s.bindThread(args[1], args[2], args[3]) })
		}
	case "pack":
		if len(args) == 3 {
			return s.packThread(args[1], args[2], out)
		}
	case "unpack":
		if len(args) == 5 && args[1] == "--accept-native-merge" && threadUUID.MatchString(args[2]) {
			return s.unpackThread(args[2], args[3], args[4], out)
		}
	}
	return errors.New(threadUsage)
}

func (s store) bindThread(id, cwd, path string) error {
	t, err := s.load()
	if err != nil {
		return err
	}
	if i := t.index(id); i < 0 || t.Entries[i].Kind != "local" {
		return errors.New("thread bind requires a local entry; no guest or Bay entry can authorize host OMP")
	}
	bindings, err := s.bindings()
	if err != nil {
		return err
	}
	h, err := readThreadHeader(path)
	if err != nil {
		return err
	}
	dir, err := threadCWD(cwd)
	if err != nil {
		return err
	}
	if h.CWD != dir {
		return errors.New("session cwd differs from the selected checkout; use thread pack and unpack to relocate it")
	}
	p, err := threadOMP()
	if err != nil {
		return err
	}
	b := binding{Dir: dir, Argv: []string{p, "--cwd", dir, "--resume", h.Path}, ThreadID: h.ID}
	if !validBindingText(b.Dir, b.Argv) {
		return errors.New("OMP binding contains invalid text")
	}
	if old, ok := bindings[id]; ok {
		if old.ThreadID == b.ThreadID && old.Dir == b.Dir && slices.Equal(old.Argv, b.Argv) {
			return nil
		}
		return errors.New("entry already has an authorization; review bindings and unbind it before choosing a different conversation")
	}
	bindings[id] = b
	return s.saveBindings(bindings)
}
