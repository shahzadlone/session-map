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
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativethread"
)

const threadUsage = `session-map thread list SESSION_DIR
session-map thread bind ENTRY CWD SESSION.jsonl
session-map thread pack SESSION.jsonl NEW.tar
session-map thread unpack --accept-native-merge UUID ARCHIVE.tar NEW_CWD

Bind is a LOCAL UNCONFINED launch approval. Unpack only imports data: native OMP
can replace prefix copies of that UUID across its profile, or create a fork.
Review its result, then bind explicitly. See docs/thread.md.`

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
	if !nativethread.Journal(path) {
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
	return decodeThreadHeader(f, abs)
}

func decodeThreadHeader(r io.Reader, path string) (threadInfo, error) {
	var info threadInfo
	scan := bufio.NewScanner(r)
	for n := 0; n < 2 && scan.Scan(); n++ {
		var row threadFields
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			break
		}
		id, cwd := row.text("id"), row.text("cwd")
		switch nativethread.Header(n, row.text("type"), id, cwd) {
		case nativethread.HeaderTitle:
			info.Title = row.text("title")
			continue
		case nativethread.HeaderSession:
			info.ID, info.CWD, info.Path = id, cwd, path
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
	sel := threadSelection{prior: b}
	return nativethread.Drive(nativethread.CheckApproval, sel.effect)
}

func (s store) threadCommand(cmd string, args []string, out io.Writer) error {
	verb := nativethread.Request(cmd, args)
	switch verb {
	case nativethread.Help:
		_, err := fmt.Fprintln(out, threadUsage)
		return err
	case nativethread.List:
		sel := threadSelection{bucket: args[1], out: out}
		return nativethread.Drive(verb, sel.effect)
	case nativethread.Bind:
		sel := threadSelection{store: s, id: args[1], cwd: args[2], path: args[3]}
		return s.locked(func() error { return nativethread.Drive(verb, sel.effect) })
	case nativethread.Pack:
		return (&threadTransfer{store: s, source: args[1], archive: args[2], out: out}).run(verb)
	case nativethread.Unpack:
		return (&threadTransfer{store: s, expected: args[2], archive: args[3], checkout: args[4], out: out}).run(verb)
	default:
		return errors.New(threadUsage)
	}
}

type threadSelection struct {
	store
	id, cwd, path, bucket string
	out                   io.Writer
	dirs                  []os.DirEntry
	list                  []threadInfo
	header                threadInfo
	prior, requested      binding
	approvals             map[string]binding
}

func observed(yes bool) uint64 {
	if yes {
		return 1
	}
	return 2
}

func (s *threadSelection) effect(op string, _ uint64) (uint64, error) {
	var err error
	switch op {
	case "open session bucket":
		s.dirs, err = os.ReadDir(s.bucket)
		s.list = []threadInfo{}
	case "next candidate":
		if len(s.dirs) == 0 {
			return 3, nil
		}
		d := s.dirs[0]
		s.dirs = s.dirs[1:]
		if d.Type().IsRegular() && nativethread.Journal(d.Name()) {
			s.path = filepath.Join(s.bucket, d.Name())
			return 2, nil
		}
	case "selected header":
		s.header, err = readThreadHeader(s.path)
	case "append candidate":
		s.list = append(s.list, s.header)
	case "report candidates":
		err = json.NewEncoder(s.out).Encode(s.list)
	case "lookup local entry":
		t, err := s.load()
		if err != nil {
			return 0, err
		}
		i := t.index(s.id)
		return observed(i >= 0 && nativethread.LocalEntry(t.Entries[i].Kind)), nil
	case "load private approvals":
		s.approvals, err = s.bindings()
	case "resolve selected checkout":
		s.cwd, err = threadCWD(s.cwd)
	case "selected checkout verdict":
		return observed(nativethread.SessionResult(false, s.header.ID, s.header.ID, s.cwd, s.cwd, s.header.CWD) == nativethread.SameID), nil
	case "construct exact approval":
		omp, err := threadOMP()
		if err != nil {
			return 0, err
		}
		s.requested = binding{Dir: s.cwd, Argv: []string{omp, "--cwd", s.cwd, "--resume", s.header.Path}, ThreadID: s.header.ID}
		return observed(validBindingText(s.requested.Dir, s.requested.Argv)), nil
	case "lookup prior approval":
		var exists bool
		s.prior, exists = s.approvals[s.id]
		return observed(!exists), nil
	case "prior shape":
		b := &s.prior
		return observed(nativethread.Authorization(b.local(), b.ThreadID, b.Dir, b.Argv)), nil
	case "same approval":
		b, old := &s.requested, &s.prior
		return observed(nativethread.SameBinding(old.ThreadID, old.Dir, old.Argv[0], old.Argv[4], b.ThreadID, b.Dir, b.Argv[0], b.Argv[4])), nil
	case "persist exact approval":
		s.approvals[s.id] = s.requested
		err = s.saveBindings(s.approvals)
	case "approved header":
		s.header, err = readThreadHeader(s.prior.Argv[4])
	case "resume verdict":
		// Failed canonicalization supplies no absolute directory. Vive preserves
		// the different-conversation refusal ahead of the stale-checkout one.
		dir, _ := threadCWD(s.prior.Dir)
		return uint64(nativethread.SessionResult(false, s.prior.ThreadID, s.header.ID, s.prior.Dir, dir, s.header.CWD)) + 1, nil
	default:
		return 0, fmt.Errorf("unknown native selection effect %q", op)
	}
	return 1, err
}
