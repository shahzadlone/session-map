package sessionmap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativeharness"
	"github.com/shahzadlone/session-map/internal/nativethread"
)

const harnessUsage = `session-map harness KIND inspect JOURNAL
session-map harness KIND bind ENTRY CWD JOURNAL
session-map harness KIND pack|unpack ...
KIND is pi, codex or claude. Bind authorizes LOCAL UNCONFINED execution, not a VM. Inspect and transfer do not bind or launch. For OMP use session-map thread.`

type harnessAdapter interface {
	inspect(path string) (threadInfo, error)
	launch(exe, cwd, path, id string) ([]string, error)
	verify(b binding) error
	transfer(args []string, out io.Writer) error
}

func (s store) adapter(name string) harnessAdapter {
	switch nativeharness.Kind(name) {
	case nativeharness.Pi:
		return piAdapter{s}
	case nativeharness.Codex:
		return codexAdapter{s}
	case nativeharness.Claude:
		return claudeAdapter{s}
	}
	return nil
}
func harnessLeaseKey(kind, id string) string { return kind + "\x00" + id }
func (s store) harnessLease(kind, id string) (*os.File, error) {
	return s.acquireThreadLease(harnessLeaseKey(kind, id), false)
}
func harnessExecutable(name string) (string, error) {
	key := "SESSION_MAP_" + strings.ToUpper(name)
	exe := os.Getenv(key)
	if exe == "" {
		exe = name
	} else if !filepath.IsAbs(exe) {
		return "", fmt.Errorf("%s must be an absolute executable path", key)
	}
	p, err := exec.LookPath(exe)
	if err == nil && !filepath.IsAbs(p) {
		err = errors.New("harness executable must be an absolute path")
	}
	return p, err
}

const maxWitness = 64 << 10

type harnessWitness struct {
	Executable  string `json:"program_path"`
	ExecDev     uint64 `json:"program_device"`
	ExecIno     uint64 `json:"program_inode"`
	ExecSize    int64  `json:"program_size"`
	ExecTime    int64  `json:"program_mtime_ns"`
	JournalDev  uint64 `json:"journal_device"`
	JournalIno  uint64 `json:"journal_inode"`
	PrefixBytes int64  `json:"prefix_bytes"`
	Prefix      string `json:"prefix_sha256"`
}

func witnessJournal(exe, path string, n int64) (harnessWitness, error) {
	var w harnessWitness
	st, err := os.Stat(exe)
	if err != nil {
		return w, err
	}
	if !st.Mode().IsRegular() || syscall.Access(exe, 1) != nil {
		return w, errors.New("approved harness is not executable")
	}
	stat := st.Sys().(*syscall.Stat_t)
	w.ExecDev, w.ExecIno, w.ExecSize, w.ExecTime = uint64(stat.Dev), stat.Ino, st.Size(), st.ModTime().UnixNano()
	w.Executable = exe
	f, err := openJournalFile(path)
	if err != nil {
		return w, err
	}
	defer f.Close()
	st, err = f.Stat()
	if err != nil {
		return w, err
	}
	stat = st.Sys().(*syscall.Stat_t)
	w.JournalDev, w.JournalIno = uint64(stat.Dev), stat.Ino
	if n == -1 {
		n = min(st.Size(), int64(maxWitness))
	}
	if n <= 0 || n > maxWitness || n > st.Size() {
		return w, errors.New("empty, truncated or invalid selected journal")
	}
	h := sha256.New()
	if _, err = io.CopyN(h, f, n); err != nil {
		return w, err
	}
	w.PrefixBytes, w.Prefix = n, hex.EncodeToString(h.Sum(nil))
	return w, nil
}
func sameHarness(a, b binding) bool {
	return a.Harness == b.Harness && a.HarnessID == b.HarnessID && a.Journal == b.Journal && (a.Witness == b.Witness || a.Witness != nil && b.Witness != nil && *a.Witness == *b.Witness)
}
func verifyHarness(b binding, opening bool) error {
	a := (store{}).adapter(b.Harness)
	if a == nil || len(b.Argv) == 0 || b.Witness == nil || !nativeharness.ValidShape(b.Harness, b.HarnessID, b.Journal, b.local(), b.ThreadID != "") {
		return errors.New("invalid native harness approval")
	}
	w, err := witnessJournal(b.Argv[0], b.Journal, b.Witness.PrefixBytes)
	if err != nil {
		return err
	}
	if w != *b.Witness {
		return errors.New("harness executable or approved journal changed; review before rebinding")
	}
	dir, err := threadCWD(b.Dir)
	if err != nil {
		return err
	}
	if dir != b.Dir {
		return errors.New("approved checkout moved; refusing resume")
	}
	if opening {
		// The adapter independently checks journal identity, cwd, native lookup
		// and the exact approved argv. Never perform an active lookup on list.
		return a.verify(b)
	}
	info, err := a.inspect(b.Journal)
	if err != nil {
		return err
	}
	if nativethread.SessionResult(false, b.HarnessID, info.ID, b.Dir, dir, info.CWD) != nativethread.SameID {
		return errors.New("native conversation or checkout changed; refusing resume")
	}
	return nil
}
func (s store) harnessCommand(args []string, out io.Writer) error {
	action := nativeharness.Request(args)
	if action == nativeharness.Help {
		_, err := fmt.Fprintln(out, harnessUsage)
		return err
	}
	if action == nativeharness.Invalid {
		return errors.New(harnessUsage)
	}
	kind := args[0]
	a := s.adapter(kind)
	switch action {
	case nativeharness.Inspect:
		info, err := a.inspect(args[2])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(info)
	case nativeharness.Transfer:
		return a.transfer(args[1:], out)
	case nativeharness.Bind:
		return s.locked(func() error {
			id := args[2]
			var b binding
			var bindings map[string]binding
			return nativeharness.BindSession(func(op nativeharness.Effect) (uint64, error) {
				switch op {
				case nativeharness.Local:
					t, err := s.load()
					if err != nil {
						return 0, err
					}
					i := t.index(id)
					if i >= 0 && t.Entries[i].Kind == "local" {
						return 1, nil
					}
					return 0, nil
				case nativeharness.InspectSelection:
					cwd, err := threadCWD(args[3])
					if err != nil {
						return 0, err
					}
					info, err := a.inspect(args[4])
					if err != nil {
						return 0, err
					}
					if !nativethread.PackedID(info.ID, info.ID) || info.CWD != cwd || !filepath.IsAbs(info.Path) {
						return 0, nil
					}
					b = binding{Dir: cwd, Harness: kind, HarnessID: info.ID, Journal: info.Path}
					return 1, nil
				case nativeharness.Construct:
					exe, err := harnessExecutable(kind)
					if err != nil {
						return 0, err
					}
					b.Argv, err = a.launch(exe, b.Dir, b.Journal, b.HarnessID)
					if err != nil {
						return 0, err
					}
					if len(b.Argv) == 0 || b.Argv[0] != exe || !validBindingText(b.Dir, b.Argv) {
						return 0, errors.New("invalid harness launch arguments")
					}
					w, err := witnessJournal(exe, b.Journal, -1)
					b.Witness = &w
					return 1, err
				case nativeharness.Verify:
					return 1, verifyHarness(b, true)
				case nativeharness.Prior:
					var err error
					bindings, err = s.bindings()
					if err != nil {
						return 0, err
					}
					old, ok := bindings[id]
					if !ok {
						return 0, nil
					}
					if old.Harness == kind && old.HarnessID == b.HarnessID && old.Journal == b.Journal && old.Dir == b.Dir && slices.Equal(old.Argv, b.Argv) && verifyHarness(old, false) == nil {
						return 1, nil
					}
					return 2, nil
				case nativeharness.Save:
					bindings[id] = b
					return 1, s.saveBindings(bindings)
				default:
					return 0, errors.New("unknown harness binding effect")
				}
			})
		})
	}
	return errors.New(harnessUsage)
}
