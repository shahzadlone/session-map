// Package sessionmap owns a portable tree, separate from the machine's launch authorizations.
package sessionmap

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/shahzadlone/session-map/internal/nativeharness"
	"github.com/shahzadlone/session-map/internal/nativepersistence"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

type entry = nativetree.Entry

type tree struct {
	Version int     `json:"version"`
	Entries []entry `json:"entries"`
	indexed *nativetree.Map
}
type binding struct {
	Dir       string             `json:"cwd,omitempty"`
	Argv      []string           `json:"argv,omitempty"`
	Recipe    *recipeApproval    `json:"recipe,omitempty"`
	ThreadID  string             `json:"omp_session_id,omitempty"`
	Harness   string             `json:"harness,omitempty"`
	HarnessID string             `json:"harness_session_id,omitempty"`
	Journal   string             `json:"journal,omitempty"`
	Witness   *harnessWitness    `json:"harness_witness,omitempty"`
	Container *containerApproval `json:"container,omitempty"`
}

func (b binding) local() bool { return b.Recipe == nil && b.Container == nil && len(b.Argv) != 0 }

type store struct{ path, private string }

func validEntryID(s string) bool { return nativetree.EntryID(s) }

const maxBytes = nativepersistence.MaxBytes

func newID() (string, error) {
	var raw [16]byte
	_, err := rand.Read(raw[:])
	return hex.EncodeToString(raw[:]), err
}
func cleanName(s string) bool {
	return len(s) <= 256 && strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}
func (t *tree) index(id string) int {
	if t.indexed == nil && t.validate() != nil {
		return -1
	}
	return t.indexed.Index(id)
}

func (t *tree) validate() error {
	var err error
	t.indexed, err = nativetree.Validate(t.Version, t.Entries, cleanName, publicRepo)
	return err
}
func locations(path string) (store, error) {
	cfg, err := os.UserConfigDir()
	if err != nil && path == "" {
		return store{}, err
	}
	if path == "" {
		if !filepath.IsAbs(cfg) {
			return store{}, errors.New("config home must be absolute")
		}
		path = filepath.Join(cfg, "session-map", "map.json")
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return store{}, err
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return store{}, e
		}
		base = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(base) {
		return store{}, errors.New("state home must be absolute")
	}
	private := filepath.Join(base, "session-map")
	if path == private || strings.HasPrefix(path, private+"/") {
		return store{}, errors.New("portable map cannot live in the bindings directory")
	}
	return store{path, private}, nil
}
func (s store) bindingsPath() string {
	sum := sha256.Sum256([]byte(s.path))
	return filepath.Join(s.private, hex.EncodeToString(sum[:])+".json")
}
func privateInfo(st os.FileInfo) bool { return nativepersistence.PrivateInfo(st) }
func (s store) checkPrivate(create bool) error {
	return nativepersistence.CheckDirectory(s.private, create)
}
func readJSON(path string, dst any, private bool) error {
	return nativepersistence.ReadJSON(path, dst, private)
}
func (s store) load() (tree, error) {
	var t tree
	err := readJSON(s.path, &t, false)
	if err == nil {
		err = t.validate()
	}
	return t, err
}
func (s store) bindings() (map[string]binding, error) {
	b := map[string]binding{}
	err := readJSON(s.bindingsPath(), &b, true)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err == nil && b == nil {
		err = errors.New("invalid bindings object")
	}
	if err == nil {
		for id, v := range b {
			facts := nativetree.BindingFacts{
				ID: id, Container: v.Container != nil, Recipe: v.Recipe != nil, Thread: v.ThreadID != "",
				DirPresent: v.Dir != "", AbsoluteDir: filepath.IsAbs(v.Dir),
				Argv: len(v.Argv) != 0, AbsoluteArgv: len(v.Argv) != 0 && filepath.IsAbs(v.Argv[0]),
			}
			if a := v.Container; a != nil {
				facts.ValidContainer = a.valid()
			}
			if a := v.Recipe; a != nil {
				facts.Bay, facts.Digest = a.Bay, a.Digest
				facts.AbsoluteRecipe, facts.PublicRepo = filepath.IsAbs(a.Path), publicRepo(a.Repo)
			}
			if (v.Harness == "") != (v.Witness == nil) || !nativeharness.ValidShape(v.Harness, v.HarnessID, v.Journal, v.local(), v.ThreadID != "") {
				return nil, errors.New("invalid native harness approval")
			}
			if err := facts.Validate(); err != nil {
				return nil, err
			}
		}
	}
	return b, err
}

// Each edit is a short transaction serialized on the map's parent directory;
// the directory inode survives atomic replacement of either JSON document.
func (s store) locked(fn func() error) error {
	dir, err := s.lockDirectory()
	if err != nil {
		return err
	}
	defer dir.Close()
	return fn()
}
func (s store) lockDirectory() (*os.File, error) {
	dir, err := os.Open(filepath.Dir(s.path))
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}
func save(path string, data any) error { return publish(path, data, false) }
func publish(path string, data any, noReplace bool) error {
	return nativepersistence.Publish(path, data, noReplace, false)
}
func savePrivate(path string, data any) error {
	return nativepersistence.Publish(path, data, false, true)
}
func removePrivate(path string) error { return nativepersistence.RemovePrivate(path) }
func (s store) saveBindings(b map[string]binding) error {
	return savePrivate(s.bindingsPath(), b)
}
