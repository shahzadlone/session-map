package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/shahzadlone/session-map/internal/nativeprofile"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

// Configured and recorded controller state, NOT inspection of the guest.
type ProfileStatus struct {
	Version    int       `json:"version"`
	ID         string    `json:"id"`
	Bay        string    `json:"bay_id"`
	Profile    string    `json:"profile"`
	State      string    `json:"state"`
	Selection  string    `json:"selection"`
	Applied    string    `json:"recorded_applied"`
	Resolved   string    `json:"resolved"`
	Network    string    `json:"network"`
	EntryMode  string    `json:"entry_mode"`
	Image      string    `json:"image"`
	Source     string    `json:"source"`
	ObservedAt time.Time `json:"observed_at"`
}

func (p ProfileStatus) Summary() string {
	s := p.Profile
	if p.Selection != "" {
		if p.Profile == "following" {
			s += " " + p.Selection
		} else {
			s += fmt.Sprintf(" %.12s", p.Selection)
		}
	}
	if p.Applied != "" {
		s += fmt.Sprintf("; recorded applied %.12s", p.Applied)
	}
	if p.Resolved != "" {
		s += fmt.Sprintf("; resolved %.12s", p.Resolved)
	}
	return fmt.Sprintf("Profile: %s (%s); configured network: %s; entry: %s; image: %.12s. Source: %s at %s; guest files not inspected.", s, p.State, p.Network, p.EntryMode, p.Image, p.Source, p.ObservedAt.Format(time.RFC3339))
}

type profileEvidence struct {
	Version   int     `json:"version"`
	ID        string  `json:"id"`
	Network   string  `json:"network"`
	EntryKind *string `json:"entry_kind"`
	Image     string  `json:"image"`
}

func (f profileEvidence) status(e entry, selection, applied, resolved string, planned bool) (ProfileStatus, error) {
	mode := ""
	if f.EntryKind != nil {
		mode = *f.EntryKind
	} else if planned {
		return ProfileStatus{}, errors.New("incomplete local Bay profile plan")
	}
	kind, state, err := nativeprofile.Classify(f.Version, planned, e.Bay, f.ID, selection, applied, resolved, f.Network, mode, f.Image)
	if err != nil {
		return ProfileStatus{}, err
	}
	source := "local Bay registry (list --json); plan not observed"
	if planned {
		source = "local Bay plan --json"
	}
	if mode == "" {
		mode = "unspecified" // Legacy Bay infers a mode from argv; do not expose or inspect it.
	}
	return ProfileStatus{
		Version: 1, ID: e.ID, Bay: e.Bay, Profile: kind, State: state,
		Selection: selection, Applied: applied, Resolved: resolved, Network: f.Network,
		EntryMode: mode, Image: f.Image, Source: source, ObservedAt: time.Now().UTC(),
	}, nil
}

// Registry listing cannot resolve a channel. Use it separately, without a
// synthetic resolution, when the runtime/profile stores aren't present or
// when Bay can't supply its plan. Listing does not acquire project locks.
func registryProfile(e entry) (ProfileStatus, error) {
	var list []struct {
		profileEvidence
		Selection string `json:"profile"`
		Applied   string `json:"applied_profile"`
	}
	if err := bayJSON(&list, "list", "--json"); err != nil || list == nil {
		return ProfileStatus{}, errors.New("local Bay profile status unavailable")
	}
	found := -1
	for i := range list {
		if list[i].ID == e.Bay {
			if found != -1 {
				return ProfileStatus{}, errors.New("ambiguous local Bay project identity")
			}
			found = i
		}
	}
	if found < 0 {
		return ProfileStatus{}, errors.New("no registered local Bay project for this entry")
	}
	f := &list[found]
	return f.status(e, f.Selection, f.Applied, "", false)
}

// Match the initialized runtime layout used by Bay's pinned MSB driver.
// Its state probe otherwise creates directories and socket/firmware aliases.
func bayRuntimeAlias(root string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", os.Geteuid(), root)))
	return fmt.Sprintf("/tmp/b%x", sum[:8])
}

func bayPlanReady(id, selection string) bool {
	if id == "" || !bayRegistryReady(id) {
		return false
	}
	root := bayRegistryRoot()
	if selection != "" {
		// Resolving even an unknown @channel opens profiles/ with mkdir.
		st, err := os.Lstat(filepath.Join(root, "profiles"))
		if err != nil || !st.IsDir() {
			return false
		}
	}
	return bayRuntimeReady(root)
}

func bayRuntimeReady(root string) bool {
	for _, dir := range [...]string{"runtime/home", "runtime/lib", "runtime/tmp", "runtime/images"} {
		if st, err := os.Lstat(filepath.Join(root, dir)); err != nil || !st.IsDir() {
			return false
		}
	}
	// Even `msb --local list` initializes its SQLite registry on first use.
	// Leave an empty/missing runtime untouched and show registry-only evidence.
	for _, name := range [...]string{"msb.db", "msb.db.migration.lock"} {
		st, err := os.Lstat(filepath.Join(root, "runtime/db", name))
		if err != nil || !st.Mode().IsRegular() || name == "msb.db" && st.Size() == 0 {
			return false
		}
	}
	for _, link := range [...]string{filepath.Join(root, "runtime/lib/libkrunfw.so"), filepath.Join(root, "runtime/lib/libkrunfw.so.5"), filepath.Join(bayRuntimeAlias(root), "m")} {
		if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
			return false
		}
	}
	return true
}

func (s store) profileStatus(e entry) (ProfileStatus, error) {
	if e.Kind != "bay" || !nativetree.BayID(e.Bay) || !validEntryID(e.ID) {
		return ProfileStatus{}, errors.New("select a Bay leaf to inspect its local profile")
	}
	if !bayRegistryReady("") {
		return ProfileStatus{}, errors.New("profile status unavailable: no initialized local Bay registry")
	}
	registry, err := registryProfile(e)
	if err != nil || !bayPlanReady(e.Bay, registry.Selection) {
		return registry, err
	}
	var p struct {
		profileEvidence
		Selection *string `json:"profile_selection"`
		Applied   *string `json:"applied_profile"`
		Resolved  *string `json:"resolved_profile"`
	}
	if err := bayJSON(&p, "plan", "--json", e.Bay); err != nil {
		return registry, nil
	}
	if p.Selection == nil || p.Applied == nil || p.Resolved == nil {
		return ProfileStatus{}, errors.New("incomplete local Bay profile plan")
	}
	return p.status(e, *p.Selection, *p.Applied, *p.Resolved, true)
}

func (s store) profileCommand(args []string, out io.Writer) error {
	e, asJSON, err := s.observationEntry("profile", args)
	if err != nil {
		return err
	}
	p, err := s.profileStatus(e)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(out).Encode(p)
	}
	_, err = fmt.Fprintln(out, p.Summary())
	return err
}
