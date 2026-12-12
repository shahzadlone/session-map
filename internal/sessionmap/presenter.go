package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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

var herdrPaneID = regexp.MustCompile(`^w[1-9][0-9]*:p[1-9][0-9]*$`)
var presenterUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func rexID(id, kind string) bool {
	uuid, ok := strings.CutPrefix(id, kind+":")
	return ok && presenterUUID.MatchString(uuid)
}

func (p presenterPin) validTarget() bool {
	if !filepath.IsAbs(p.Socket) || strings.IndexByte(p.Socket, 0) >= 0 {
		return false
	}
	switch p.Provider {
	case "herdr":
		return p.Session == "" && herdrPaneID.MatchString(p.Target)
	case "rex":
		return rexID(p.Session, "session") && rexID(p.Target, "block")
	}
	return false
}

// Hash the actual private launch authority, not just the entry kind. Even an
// unbound manual pin records the hash of the empty binding, not a wildcard.
func (s store) presenterBindingDigest(e entry) (string, error) {
	if e.Kind != "local" && e.Kind != "container" {
		return "", nil
	}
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
	if !opaque.MatchString(id) {
		return errors.New("invalid entry ID")
	}
	err := s.checkPrivate(false)
	if err == nil {
		err = os.Remove(s.presenterPath(id))
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s store) presenterCommand(args []string, out io.Writer) error {
	bad := func() error { return errors.New(presenterUsage) }
	if len(args) < 2 || !opaque.MatchString(args[1]) {
		return bad()
	}
	op, id := args[0], args[1]
	var p presenterPin
	switch op {
	case "pin":
		switch {
		case len(args) == 5 && args[2] == "herdr":
			p.Provider, p.Socket, p.Target = args[2], args[3], args[4]
		case len(args) == 6 && args[2] == "rex":
			p.Provider, p.Socket, p.Session, p.Target = args[2], args[3], args[4], args[5]
		default:
			return bad()
		}
		if !p.validTarget() {
			return errors.New("presenter pin requires an absolute local socket and full native IDs, not labels or indexes")
		}
	case "inspect", "focus", "unpin":
		if len(args) != 2 {
			return bad()
		}
	default:
		return bad()
	}
	return s.locked(func() error {
		t, err := s.load()
		if err != nil {
			return err
		}
		i := t.index(id)
		if i < 0 || t.Entries[i].Kind == "group" {
			return errors.New("presenter requires an existing map leaf")
		}
		if op == "unpin" {
			return s.clearPresenterPin(id)
		}
		e := t.Entries[i]
		if op == "pin" {
			p.Kind, p.Bay = e.Kind, e.Bay
		} else {
			err = s.checkPrivate(false)
			if err == nil {
				err = readJSON(s.presenterPath(id), &p, true)
			}
			if errors.Is(err, os.ErrNotExist) {
				return errors.New("no presenter pinned for this entry")
			}
			if err != nil {
				return err
			}
			if !p.validTarget() || p.Instance == "" || (p.Provider == "herdr" && p.Terminal == "") || p.Kind != e.Kind || p.Bay != e.Bay {
				return errors.New("invalid or changed presenter binding; pin the intended target again")
			}
		}
		o := presenterObservation{Provider: p.Provider, Session: p.Session, Target: p.Target, Activity: "unknown", Source: "unverified"}
		digest, err := s.presenterBindingDigest(e)
		if err != nil {
			return err
		}
		if op != "pin" && p.BindingDigest != digest {
			err = errors.New("machine binding changed; pin the intended target again")
		} else {
			p.BindingDigest = digest
			switch p.Provider {
			case "herdr":
				err = p.herdrObserve(&o, op == "focus")
			case "rex":
				err = p.rexObserve(&o, op == "focus")
			}
		}
		o.ObservedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err != nil {
			if op == "inspect" {
				if e := json.NewEncoder(out).Encode(o); e != nil {
					return e
				}
			}
			return fmt.Errorf("%s presenter %s: %w", p.Provider, op, err)
		}
		o.Verified = true
		if op == "pin" {
			if err := s.checkPrivate(true); err != nil {
				return err
			}
			if err := save(s.presenterPath(id), p); err != nil {
				return err
			}
		}
		return json.NewEncoder(out).Encode(o)
	})
}
