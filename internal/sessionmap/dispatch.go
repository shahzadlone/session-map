package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/shahzadlone/session-map/internal/nativeapp"
)

// The Vive command controller requests named effects on one Go-owned context.
// It has no ambient executable path, map pointer or authority carried in argv.
type invocation struct {
	store
	cmd        string
	args       []string
	out        io.Writer
	defaultMap bool
	tree       tree
	bindings   map[string]binding
	lock       *os.File
	changed    bool
	revoke     string
	newIDs     []string
}

func (s store) dispatch(cmd string, args []string, out io.Writer, defaultMap bool) error {
	x := invocation{store: s, cmd: cmd, args: args, out: out, defaultMap: defaultMap}
	defer x.close()
	return nativeapp.Dispatch(cmd, args, x.effect)
}
func (x *invocation) bad() error {
	return fmt.Errorf("invalid arguments for %s; see session-map --help", x.cmd)
}

func (x *invocation) effect(op nativeapp.Operation, verb nativeapp.Verb) (uint64, error) {
	s, args, out := x.store, x.args, x.out
	var err error
	switch op {
	case nativeapp.Bad:
		if verb == 0 {
			return 0, fmt.Errorf("unknown command %q; see session-map --help", x.cmd)
		}
		return 0, x.bad()
	case nativeapp.Initialize:
		if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
			return 0, err
		}
		err = publish(s.path, tree{Version: 1, Entries: []entry{}}, true)
		if errors.Is(err, os.ErrExist) {
			err = errors.New("map already exists")
		}
	case nativeapp.Adapter:
		switch verb {
		case nativeapp.Plan:
			err = s.planCommand(args, out)
		case nativeapp.ForkMap:
			err = s.forkMap(args, out)
		case nativeapp.Thread:
			err = s.threadCommand(x.cmd, args, out)
		case nativeapp.Presenter:
			err = s.presenterCommand(args, out)
		case nativeapp.Container:
			err = s.containerCommand(args, out)
		case nativeapp.ImportMap:
			err = s.importMap(args, out)
		case nativeapp.Recovery:
			err = s.recoveryCommand(args, out)
		case nativeapp.Checkpoint:
			err = s.checkpointCommand(args, out)
		case nativeapp.Peer:
			err = s.peerCommand(args, out)
		case nativeapp.Transfer:
			err = s.transferCommand(args, out)
		case nativeapp.Harness:
			err = s.harnessCommand(args, out)
		case nativeapp.Profile:
			err = s.profileCommand(args, out)
		default:
			return 0, errors.New("invalid native adapter request")
		}
	case nativeapp.Lock:
		x.lock, err = s.lockDirectory()
	case nativeapp.Load:
		x.tree, err = s.load()
		if x.defaultMap && (verb == nativeapp.List || verb == nativeapp.TUI) && errors.Is(err, os.ErrNotExist) {
			return 2, nil
		}
	case nativeapp.Welcome:
		err = x.welcome(verb)
	case nativeapp.Bindings:
		x.bindings, err = s.bindings()
	case nativeapp.Read:
		switch verb {
		case nativeapp.List, nativeapp.TUI:
			err = x.browse(verb)
		case nativeapp.ListBindings:
			err = json.NewEncoder(out).Encode(x.bindings)
		case nativeapp.Enroll, nativeapp.Open:
			id := args[len(args)-1]
			i := x.tree.index(id)
			if i < 0 {
				return 0, errors.New("entry not found")
			}
			e := x.tree.Entries[i]
			if verb == nativeapp.Enroll {
				err = s.enroll(e, x.bindings[id].Recipe, out)
			} else {
				err = s.launch(e, x.bindings)
			}
		default:
			return 0, errors.New("invalid native read request")
		}
	case nativeapp.Edit:
		err = x.mutate(verb)
		if err == nil && x.changed {
			if x.revoke != "" {
				return 3, nil
			}
			return 2, nil
		}
	case nativeapp.Validate:
		err = x.tree.validate()
	case nativeapp.Revoke:
		if err = s.clearPresenterPin(x.revoke); err == nil {
			err = s.clearPeerPin(x.revoke)
		}
		if err == nil {
			err = s.revoke(x.revoke)
		}
	case nativeapp.Publish:
		err = save(s.path, x.tree)
	case nativeapp.Report:
		for _, id := range x.newIDs {
			if _, err = fmt.Fprintln(out, id); err != nil {
				break
			}
		}
	default:
		return 0, errors.New("invalid native host effect")
	}
	return 1, err
}
