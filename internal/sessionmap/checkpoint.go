package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/shahzadlone/session-map/internal/nativebay"
	"github.com/shahzadlone/session-map/internal/nativecheckpoint"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

// CheckpointStatus describes the local controller's autosave journal only.
// ObservedAt is the time we read it, not the time of a capture or push.
type CheckpointStatus struct {
	Version         int       `json:"version"`
	ID              string    `json:"id"`
	Sequence        uint64    `json:"sequence"`
	LastPush        string    `json:"last_push"`
	LocalCheckpoint string    `json:"local_checkpoint"`
	Publication     string    `json:"publication"`
	NewerWork       string    `json:"newer_work"`
	Source          string    `json:"source"`
	ObservedAt      time.Time `json:"observed_at"`
}

func (c CheckpointStatus) observationAge(now time.Time) string {
	age := now.Sub(c.ObservedAt)
	switch {
	case age < 0:
		return "age unknown (clock changed)"
	case age >= 5*time.Minute:
		return "stale observation: " + age.Truncate(time.Minute).String() + " old"
	case age >= time.Second:
		return age.Truncate(time.Second).String() + " old"
	default:
		return "just observed"
	}
}

func (c CheckpointStatus) Summary() string {
	return fmt.Sprintf("Last autosave push: %s; local checkpoint: %s; publication: %s; newer work: %s. Source: %s at %s (%s)",
		c.LastPush, c.LocalCheckpoint, c.Publication, c.NewerWork, c.Source, c.ObservedAt.Format(time.RFC3339), c.observationAge(time.Now()))
}

func bayRegistryRoot() string {
	root := os.Getenv("BAY_HOME")
	if root == "" {
		base := os.Getenv("XDG_STATE_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			base = filepath.Join(home, ".local", "state")
		}
		root = filepath.Join(base, "bay")
	}
	if !filepath.IsAbs(root) {
		return ""
	}
	return filepath.Clean(root)
}

// Bay opens its registry and project locks with create semantics, even for
// queries. An empty ID requests only the existing registry (for `list`).
// This guard does not establish ownership or enrollment; Bay checks those.
func bayRegistryReady(id string) bool {
	root := bayRegistryRoot()
	if root == "" {
		return false
	}
	for _, dir := range [...]string{"projects", "images", "locks"} {
		st, err := os.Lstat(filepath.Join(root, dir))
		if err != nil || !st.IsDir() {
			return false
		}
	}
	st, err := os.Lstat(filepath.Join(root, "owner"))
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if id == "" {
		return true
	}
	if !nativetree.BayID(id) {
		return false
	}
	st, err = os.Lstat(filepath.Join(root, "locks", id+".lock"))
	return err == nil && st.Mode().IsRegular()
}

func (s store) checkpointStatus(e entry) (CheckpointStatus, error) {
	if e.Kind != "bay" || !nativetree.BayID(e.Bay) || !validEntryID(e.ID) {
		return CheckpointStatus{}, errors.New("select a Bay leaf to inspect its local checkpoint status")
	}
	if !bayRegistryReady(e.Bay) {
		return CheckpointStatus{}, errors.New("checkpoint status unknown: no initialized local Bay registry and project lock available")
	}
	var j nativecheckpoint.Journal
	if err := bayJSON(&j, "checkpoint", "--id", e.Bay, "--status"); err != nil {
		return CheckpointStatus{}, errors.New("checkpoint status unknown: local Bay autosave journal unavailable")
	}
	publication, pushed, err := j.Classify()
	if err != nil {
		return CheckpointStatus{}, err
	}
	c := CheckpointStatus{
		Version: 1, ID: e.ID, Sequence: *j.Sequence, LastPush: "none confirmed in autosave journal",
		LocalCheckpoint: "none recorded", Publication: publication, NewerWork: "live changes unknown; no autosave observation",
		Source: "local Bay autosave journal (checkpoint --status)", ObservedAt: time.Now().UTC(),
	}
	if c.Sequence != 0 {
		c.LocalCheckpoint = fmt.Sprintf("recorded #%d (bundle %.12s)", c.Sequence, j.Bundle)
		c.NewerWork = "live changes unknown since capture"
	}
	switch pushed {
	case nativecheckpoint.Current:
		c.LastPush = fmt.Sprintf("confirmed for #%d (bundle %.12s; push time unavailable)", c.Sequence, j.Last.Bundle)
	case nativecheckpoint.Earlier:
		c.LastPush = fmt.Sprintf("confirmed for earlier capture (bundle %.12s; push time unavailable)", j.Last.Bundle)
		c.NewerWork = "later local capture than last confirmed push; live changes unknown since capture"
	}
	return c, nil
}

func (s store) observationEntry(verb string, args []string) (entry, bool, error) {
	id, asJSON, err := nativebay.Request(args)
	if err != nil || !validEntryID(id) {
		return entry{}, false, fmt.Errorf("usage: %s ENTRY [--json]", verb)
	}
	t, err := s.load()
	if err != nil {
		return entry{}, false, errors.New("unable to read or validate the session map")
	}
	i := t.index(id)
	if i < 0 {
		return entry{}, false, errors.New("entry not found")
	}
	return t.Entries[i], asJSON, nil
}

func (s store) checkpointCommand(args []string, out io.Writer) error {
	e, asJSON, err := s.observationEntry("checkpoint", args)
	if err != nil {
		return err
	}
	c, err := s.checkpointStatus(e)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(out).Encode(c)
	}
	_, err = fmt.Fprintln(out, c.Summary())
	return err
}
