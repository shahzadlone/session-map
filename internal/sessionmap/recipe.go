package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativeapp"
	"github.com/shahzadlone/session-map/internal/nativerecipe"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

type recipeApproval nativerecipe.Approval

func publicRepo(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.User == nil && nativeapp.PublicRepo(s, u.Path, strings.ToLower(u.Hostname()))
}

func (a *recipeApproval) matches(e entry) bool {
	return nativerecipe.Matches(e.Kind, e.Bay, e.Repo, e.Digest, (*nativerecipe.Approval)(a))
}

func (s store) setRecipe(t *tree, args []string) error {
	f := flags("recipe")
	repo := f.String("repo", "", "public HTTPS repository")
	digest := f.String("digest", "", "recipe SHA-256")
	clear := f.Bool("clear", false, "remove recipe metadata")
	if err := f.Parse(args); err != nil {
		return err
	}
	e := &entry{}
	if i := t.index(f.Arg(0)); i >= 0 {
		e = &t.Entries[i]
	}
	x := recipeHost{store: s, target: e, tree: t, approval: &recipeApproval{Repo: *repo, Digest: *digest}}
	return x.run(nativerecipe.Request{Mode: nativerecipe.Set, Count: f.NArg(), Clear: *clear, Kind: e.Kind,
		Repo: *repo, Digest: *digest, OldRepo: e.Repo, OldDigest: e.Digest})
}

func (s store) revoke(id string) error {
	x := recipeHost{store: s, target: &entry{ID: id}}
	return x.run(nativerecipe.Request{Mode: nativerecipe.Revoke})
}

func (s store) bindRecipe(e entry, args []string) error {
	a := &recipeApproval{Digest: e.Digest, Repo: e.Repo, Bay: e.Bay}
	if len(args) != 0 {
		a.Path = args[0]
	}
	x := recipeHost{store: s, target: &e, approval: a}
	return x.run(nativerecipe.Request{Mode: nativerecipe.Bind, Count: len(args), Kind: e.Kind, Digest: e.Digest})
}

func (s store) enroll(selected entry, shown *recipeApproval, out io.Writer) error {
	x := recipeHost{store: s, target: &selected, shown: shown, out: out}
	return s.locked(func() error {
		return x.run(nativerecipe.Request{Mode: nativerecipe.Enroll, Kind: selected.Kind, Bay: selected.Bay, Digest: selected.Digest})
	})
}

// Each descriptor and byte slice belongs to a single synchronous controller.
// No effect reopens the source pathname to obtain the bytes passed to Bay.
type recipeHost struct {
	store
	target          *entry
	tree            *tree
	approval, shown *recipeApproval
	out             io.Writer

	bindings         map[string]binding
	source, snapshot *os.File
	size             int64
	raw              []byte
	image            string
}

func (x *recipeHost) run(request nativerecipe.Request) error {
	defer func() {
		if x.source != nil {
			x.source.Close()
		}
		if x.snapshot != nil {
			x.snapshot.Close()
		}
	}()
	return nativerecipe.Run(request, x.effect)
}

func recipeFact(b bool) (uint64, error) {
	if b {
		return 1, nil
	}
	return 0, nil
}

func (x *recipeHost) effect(op nativerecipe.Effect, arg uint64) (uint64, error) {
	e, a := x.target, x.approval
	switch op {
	case nativerecipe.LoadBindings:
		var err error
		x.bindings, err = x.store.bindings()
		return 0, err
	case nativerecipe.HasBinding:
		_, present := x.bindings[e.ID]
		return recipeFact(present)
	case nativerecipe.DeleteBinding:
		delete(x.bindings, e.ID)
	case nativerecipe.SaveBindings:
		return 0, x.saveBindings(x.bindings)
	case nativerecipe.PublicRepo:
		return recipeFact(publicRepo(a.Repo))
	case nativerecipe.ValidDigest:
		return recipeFact(nativetree.Digest(a.Digest))
	case nativerecipe.SetMetadata:
		e.Digest, e.Repo = a.Digest, a.Repo
	case nativerecipe.SaveMap:
		return 0, save(x.path, x.tree)
	case nativerecipe.AbsolutePath:
		return recipeFact(filepath.IsAbs(a.Path))
	case nativerecipe.OpenRegular:
		f, err := os.OpenFile(a.Path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return 0, err
		}
		x.source = f
		st, err := f.Stat()
		if err != nil {
			return 0, err
		}
		x.size = st.Size()
		return recipeFact(st.Mode().IsRegular())
	case nativerecipe.FileSize:
		return uint64(max(x.size, 0)), nil
	case nativerecipe.ReadBytes:
		var err error
		x.raw, err = io.ReadAll(io.LimitReader(x.source, int64(arg)))
		x.source.Close()
		x.source = nil
		return uint64(len(x.raw)), err
	case nativerecipe.CheckFingerprint:
		sum := sha256.Sum256(x.raw)
		return recipeFact(nativerecipe.Fingerprint(a.Digest, &sum))
	case nativerecipe.RecipeVersion:
		var meta struct {
			Version int    `json:"version"`
			Image   string `json:"image"`
		}
		if json.Unmarshal(x.raw, &meta) != nil {
			return 0, nil
		}
		x.image = meta.Image
		return uint64(max(meta.Version, 0)), nil
	case nativerecipe.ValidImage:
		return recipeFact(nativetree.Digest(x.image))
	case nativerecipe.RecordApproval:
		x.bindings[e.ID] = binding{Recipe: a}
	case nativerecipe.ReloadTarget:
		t, err := x.load()
		if err != nil {
			return 0, err
		}
		i := t.index(e.ID)
		if i < 0 {
			return 0, nil
		}
		selected := recipeApproval{Bay: e.Bay, Repo: e.Repo, Digest: e.Digest}
		return recipeFact(selected.matches(t.Entries[i]))
	case nativerecipe.CurrentApproval:
		x.approval = x.bindings[e.ID].Recipe
		return recipeFact(x.approval.matches(*e))
	case nativerecipe.ShownApproval:
		return recipeFact(nativerecipe.SameApproval((*nativerecipe.Approval)(a), (*nativerecipe.Approval)(x.shown)))
	case nativerecipe.PriorState:
		known, err := x.recoveryKnown(*e)
		if err != nil {
			return 0, err
		}
		return recipeFact(known)
	case nativerecipe.Registered:
		phases, _, err := bayPhases("")
		if err != nil {
			return 0, fmt.Errorf("cannot verify absence in Bay registry: %w", err)
		}
		_, present := phases[a.Bay]
		return recipeFact(present)
	case nativerecipe.Snapshot:
		var err error
		x.snapshot, err = recipeDescriptor(x.private, x.raw)
		return 0, err
	case nativerecipe.RunBay:
		p, err := bayPath()
		if err != nil {
			return 0, err
		}
		cmd := exec.Command(p, "enroll", "--recipe", "/proc/self/fd/3", "--repo", a.Repo, a.Bay)
		cmd.ExtraFiles = []*os.File{x.snapshot}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, x.out, os.Stderr
		return 0, cmd.Run()
	default:
		return 0, errors.New("unknown recipe host effect")
	}
	return 0, nil
}

// Unlink before writing any approved bytes. Reopen the anonymous inode so
// the child inherits only a read-only description at offset zero.
func recipeDescriptor(private string, raw []byte) (*os.File, error) {
	tmp, err := os.CreateTemp(private, ".recipe-*")
	if err != nil {
		return nil, err
	}
	defer tmp.Close()
	if err := os.Remove(tmp.Name()); err != nil {
		return nil, err
	}
	if _, err := tmp.Write(raw); err != nil {
		return nil, err
	}
	if err := tmp.Chmod(0400); err != nil {
		return nil, err
	}
	return os.Open(fmt.Sprintf("/proc/self/fd/%d", tmp.Fd()))
}
