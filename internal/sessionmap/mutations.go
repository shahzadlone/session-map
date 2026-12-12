package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativeapp"
	"github.com/shahzadlone/session-map/internal/nativeedit"
)

// One invocation, already admitted by nativeapp under the directory lock.
// Machine bindings are private effects, never portable map edits.
type editHost struct {
	*invocation
	args    []string
	parent  string
	index   int
	folders []string
	machine map[string]binding
	cwd     string
}

func (x *invocation) mutate(verb nativeapp.Verb) error {
	h := editHost{invocation: x, args: x.args}
	apply := false
	if verb == nativeapp.Add || verb == nativeapp.ImportFolders {
		f := flags(x.cmd)
		f.StringVar(&h.parent, "parent", "", "group entry ID")
		if verb == nativeapp.ImportFolders {
			f.BoolVar(&apply, "apply", false, "write entries")
		}
		if err := f.Parse(h.args); err != nil {
			return err
		}
		h.args = f.Args()
	}
	var err error
	x.changed, err = nativeedit.Mutate(verb, h.args, h.parent != "", apply, h.effect)
	return err
}

func (h *editHost) entry() *entry { return &h.tree.Entries[h.index] }
func (h *editHost) arg(i int) string {
	if i < len(h.args) {
		return h.args[i]
	}
	return ""
}
func editFact(v bool) uint64 {
	if v {
		return 1
	}
	return 0
}

func (h *editHost) appendEntry(kind, name, bay string) error {
	id, err := newID()
	if err != nil {
		return err
	}
	h.tree.Entries = append(h.tree.Entries, entry{ID: id, Parent: h.parent, Kind: kind, Name: name, Bay: bay})
	h.newIDs = append(h.newIDs, id)
	return nil
}

func (h *editHost) readFolders() (uint64, error) {
	dirs, err := os.ReadDir(h.args[0])
	if err != nil {
		return 0, err
	}
	siblings := make(map[string]bool)
	for _, e := range h.tree.Entries {
		if e.Parent == h.parent {
			siblings[e.Name] = true
		}
	}
	rows := make([]byte, len(dirs))
	for i, d := range dirs {
		if !d.IsDir() {
			continue
		} // No folder metadata needed for ordinary files or symlinks.
		name := d.Name()
		rows[i] = nativeedit.Directory
		if strings.HasPrefix(name, ".") {
			rows[i] |= nativeedit.DotPrefix
		}
		if siblings[name] {
			rows[i] |= nativeedit.Sibling
		}
		if cleanName(name) {
			rows[i] |= nativeedit.SafeName
		}
	}
	unsafeRow, err := nativeedit.SelectFolders(rows)
	if err != nil {
		return 0, err
	}
	if unsafeRow >= 0 {
		return 0, fmt.Errorf("unsafe folder name %q", dirs[unsafeRow].Name())
	}
	h.folders = []string{} // Empty previews are JSON arrays, never null.
	for i, selected := range rows {
		if selected != 0 {
			h.folders = append(h.folders, dirs[i].Name())
		}
	}
	return uint64(len(h.folders)), nil
}

func (h *editHost) effect(op nativeedit.Operation, arg uint64) (uint64, error) {
	switch op {
	case nativeedit.Refuse:
		switch arg {
		case nativeedit.Usage:
			return 0, h.bad()
		case nativeedit.BadParent:
			return 0, errors.New("parent must be a group")
		case nativeedit.NonemptyGroup:
			return 0, errors.New("group is not empty")
		case nativeedit.NotLocal:
			return 0, errors.New("only local entries accept machine bindings")
		case nativeedit.NotBound:
			return 0, errors.New("entry is not bound")
		case nativeedit.NotDirectory:
			return 0, errors.New("binding cwd is not a directory")
		case nativeedit.NotExecutable:
			return 0, errors.New("binding program is not executable")
		case nativeedit.BadBindingText:
			return 0, errors.New("binding contains non-UTF-8 bytes")
		}
	case nativeedit.SetRecipe:
		return 0, h.setRecipe(&h.tree, h.args)
	case nativeedit.FindEntry:
		h.index = h.tree.index(h.args[0])
		if h.index < 0 {
			return 0, fmt.Errorf("entry %q not found", h.args[0])
		}
		return editFact(h.entry().Kind == "local"), nil
	case nativeedit.BindRecipe:
		return 0, h.bindRecipe(*h.entry(), h.args[1:])
	case nativeedit.GroupParent:
		i := h.tree.index(h.parent)
		return editFact(i >= 0 && h.tree.Entries[i].Kind == "group"), nil
	case nativeedit.TargetTransition:
		prior, oldBay, fresh := "", "", h.args[0]
		if arg == 0 {
			prior, oldBay, fresh = h.entry().Kind, h.entry().Bay, h.args[1]
		}
		valid, revoke := nativeapp.Target(prior, fresh, oldBay, h.arg(2), len(h.args), arg != 0)
		return editFact(valid) + editFact(revoke), nil
	case nativeedit.AddEntry:
		return 0, h.appendEntry(h.args[0], h.args[1], h.arg(2))
	case nativeedit.ReadFolders:
		return h.readFolders()
	case nativeedit.PreviewFolders:
		return 0, json.NewEncoder(h.out).Encode(h.folders)
	case nativeedit.AddFolder:
		return 0, h.appendEntry("local", h.folders[arg], "")
	case nativeedit.SetRank:
		changed := h.entry().Order != uint16(arg)
		h.entry().Order = uint16(arg)
		return editFact(changed), nil
	case nativeedit.Rename:
		h.entry().Name = h.args[1]
	case nativeedit.Reparent:
		h.entry().Parent = h.arg(1)
	case nativeedit.StageRevocation:
		e := h.entry()
		h.revoke = e.ID
		e.Repo, e.Digest = "", ""
	case nativeedit.Retarget:
		e := h.entry()
		e.Kind, e.Bay = h.args[1], h.arg(2)
	case nativeedit.HasChildren:
		id := h.entry().ID
		return editFact(slices.ContainsFunc(h.tree.Entries, func(e entry) bool { return e.Parent == id })), nil
	case nativeedit.Remove:
		h.tree.Entries = slices.Delete(h.tree.Entries, h.index, h.index+1)
	case nativeedit.LoadBindings:
		var err error
		h.machine, err = h.store.bindings()
		_, bound := h.machine[h.entry().ID]
		return editFact(bound), err
	case nativeedit.Unbind:
		delete(h.machine, h.entry().ID)
		return 0, h.saveBindings(h.machine)
	case nativeedit.ResolveDirectory:
		path, err := filepath.Abs(h.args[1])
		if err != nil {
			return 0, err
		}
		h.cwd, err = filepath.EvalSymlinks(path)
		if err != nil {
			return 0, err
		}
		d, err := os.Stat(h.cwd)
		if err != nil {
			return 0, err
		}
		return editFact(d.IsDir()), nil
	case nativeedit.Executable:
		path := h.args[3]
		p, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		return editFact(p.Mode().IsRegular() && syscall.Access(path, 1) == nil), nil
	case nativeedit.BindingText:
		return editFact(validBindingText(h.cwd, h.args[3:])), nil
	case nativeedit.Bind:
		h.machine[h.entry().ID] = binding{Dir: h.cwd, Argv: h.args[3:]}
		return 0, h.saveBindings(h.machine)
	default:
		return 0, errors.New("invalid native edit effect")
	}
	return 0, nil
}
