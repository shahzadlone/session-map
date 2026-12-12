package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepresenter"
)

const presenterUsage = `presenter pin ENTRY herdr /ABS/SOCKET PANE | pin ENTRY rex /ABS/SOCKET SESSION BLOCK | inspect ENTRY | focus ENTRY | unpin ENTRY`

// No field in a presenter pin is populated from the portable map except the
// route fingerprint. The private filename binds the pin to the map and entry.
type presenterPin struct {
	Provider      string `json:"provider"`
	Socket        string `json:"socket"`
	Session       string `json:"session,omitempty"` // Rex session UUID, never a label
	Target        string `json:"target"`            // exact pane/block ID
	Instance      string `json:"instance"`
	Terminal      string `json:"terminal,omitempty"` // Herdr's independent terminal ID
	Kind          string `json:"route_kind"`
	Bay           string `json:"bay_id,omitempty"`
	BindingDigest string `json:"binding_sha256,omitempty"`
}

type presenterObservation struct {
	Provider   string `json:"provider"`
	Session    string `json:"session,omitempty"`
	Target     string `json:"target"`
	Verified   bool   `json:"verified"`
	Focused    *bool  `json:"focused,omitempty"`
	Activity   string `json:"activity"`
	Source     string `json:"source"`
	ObservedAt string `json:"observed_at"`
}

// Hash the actual private launch authority, not just the entry kind. Even an
// unbound manual pin records the hash of the empty binding, not a wildcard.
func (s store) presenterBindingDigest(e entry) (string, error) {
	b, err := s.bindings()
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(b[e.ID])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(body)), nil
}

func (s store) presenterPath(id string) string {
	return strings.TrimSuffix(s.bindingsPath(), ".json") + ".presenter." + id + ".json"
}

// clearPresenterPin is called with the map edit lock held. Removal is local
// only; unpinning never closes a pane or needs a running presenter.
func (s store) clearPresenterPin(id string) error {
	if !validEntryID(id) {
		return errors.New("invalid entry ID")
	}
	err := removePrivate(s.presenterPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

type presenterTransaction struct {
	store
	entry   entry
	id, cmd string
	pin     presenterPin
	digest  string
	obs     presenterObservation
	liveErr error
	out     io.Writer
}

func (s store) presenterCommand(args []string, out io.Writer) error {
	var argv [6]string
	copy(argv[:], args)
	mode := nativepresenter.Request(len(args), validEntryID(argv[1]), argv)
	x := presenterTransaction{store: s, id: argv[1], cmd: argv[0], out: out}
	switch mode {
	case nativepresenter.BadUsage:
		return errors.New(presenterUsage)
	case nativepresenter.BadTarget:
		return errors.New("presenter pin requires an absolute local socket and full native IDs, not labels or indexes")
	case nativepresenter.PinHerdr:
		x.pin.Provider, x.pin.Socket, x.pin.Target = argv[2], argv[3], argv[4]
	case nativepresenter.PinRex:
		x.pin.Provider, x.pin.Socket, x.pin.Session, x.pin.Target = argv[2], argv[3], argv[4], argv[5]
	}
	return s.locked(func() error {
		t, err := s.load()
		if err != nil {
			return err
		}
		if i := t.index(x.id); i >= 0 {
			x.entry = t.Entries[i]
		}
		return nativepresenter.Present(mode, x.entry.Kind, x.effect)
	})
}

// Only Vive selects the next effect. In particular, backend errors are facts
// that may authorize reporting an unverified inspection, never saving a pin.
func (x *presenterTransaction) effect(op nativepresenter.Operation, arg uint64) (uint64, error) {
	p := &x.pin
	switch op {
	case nativepresenter.Refuse:
		switch arg {
		case 1:
			return 0, errors.New("presenter requires an existing map leaf")
		case 2:
			return 0, errors.New("invalid or changed presenter binding; pin the intended target again")
		case 3:
			x.liveErr = errors.New("machine binding changed; pin the intended target again")
		}
		return 0, fmt.Errorf("%s presenter %s: %w", p.Provider, x.cmd, x.liveErr)
	case nativepresenter.Remove:
		return 1, x.clearPresenterPin(x.id)
	case nativepresenter.LoadPin:
		err := readJSON(x.presenterPath(x.id), p, true)
		if errors.Is(err, os.ErrNotExist) {
			err = errors.New("no presenter pinned for this entry")
		}
		if err != nil {
			return 0, err
		}
		return nativepresenter.SavedBackend(p.Provider, p.Socket, p.Session, p.Target, p.Instance, p.Terminal, p.Kind, p.Bay, x.entry.Kind, x.entry.Bay), nil
	case nativepresenter.HashBinding:
		var err error
		x.digest, err = x.presenterBindingDigest(x.entry)
		return 1, err
	case nativepresenter.CompareBinding:
		if nativepresenter.SameBinding(p.BindingDigest, x.digest) {
			return 1, nil
		}
		return 0, nil
	case nativepresenter.HerdrCall:
		x.liveErr = p.herdrObserve(&x.obs, arg != 0)
	case nativepresenter.RexCall:
		x.liveErr = p.rexObserve(arg != 0)
	case nativepresenter.SavePin:
		p.Kind, p.Bay, p.BindingDigest = x.entry.Kind, x.entry.Bay, x.digest
		return 1, savePrivate(x.presenterPath(x.id), p)
	case nativepresenter.Report:
		o := &x.obs
		o.Source = [...]string{"unverified", "herdr.pane", "rex.session.describe_block"}[arg]
		o.Provider, o.Session, o.Target, o.Verified = p.Provider, p.Session, p.Target, arg != 0
		if o.Activity == "" {
			o.Activity = "unknown"
		}
		o.ObservedAt = time.Now().UTC().Format(time.RFC3339Nano)
		return 1, json.NewEncoder(x.out).Encode(o)
	default:
		return 0, errors.New("unknown presenter effect")
	}
	if x.liveErr != nil {
		return 0, nil
	}
	return 1, nil
}
