package sessionmap

import (
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/shahzadlone/session-map/internal/nativerecovery"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

type recoveryInventory struct {
	Kind        string   `json:"kind"`
	Destination string   `json:"destination_owner,omitempty"`
	Projects    []string `json:"projects"`
}

func (v recoveryInventory) valid() bool {
	if !nativerecovery.Inventory(v.Kind, v.Destination, len(v.Projects)) {
		return false
	}
	seen := make(map[string]bool, len(v.Projects))
	for _, id := range v.Projects {
		if !nativetree.BayID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// No source path, key path, verifier diagnostics or raw project envelope is persisted.
type RecoveryReceipt struct {
	recoveryInventory
	SHA256           string `json:"archive_sha256"`
	VerifiedAt       string `json:"verified_at"`
	SourceLabel      string `json:"operator_source_label,omitempty"`
	OperatorBackupAt string `json:"operator_backup_at,omitempty"`
}
type recoveryVerification struct {
	Receipt RecoveryReceipt   `json:"receipt"`
	Entries map[string]string `json:"entry_projects"`
}
type RecoveryDrill struct {
	Entry      string `json:"entry"`
	Project    string `json:"project"`
	SHA256     string `json:"archive_sha256"`
	AttestedAt string `json:"operator_attested_at"`
}
type RecoveryOwner struct {
	Entry       string `json:"entry"`
	Project     string `json:"project"`
	Owner       string `json:"owner"`
	Generation  uint64 `json:"generation"`
	Phase       string `json:"phase"`
	Destination string `json:"destination_owner,omitempty"`
	ObservedAt  string `json:"observed_at"`
}
type recoveryLedger struct {
	Version       int                    `json:"version"`
	Verifications []recoveryVerification `json:"verifications,omitempty"`
	Drills        []RecoveryDrill        `json:"operator_drills,omitempty"`
	Owners        []RecoveryOwner        `json:"owner_observations,omitempty"`
}

func recoveryNow() string        { return time.Now().UTC().Format(time.RFC3339Nano) }
func recoveryTime(s string) bool { _, err := time.Parse(time.RFC3339Nano, s); return err == nil }
func recoveryLabel(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 80 || strings.TrimSpace(s) == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(" ._-", c)) {
			return false
		}
	}
	return true
}

func (s store) recoveryPath() string { return s.bindingsPath() + ".recovery.json" }
func (s store) readRecoveryLedger() (recoveryLedger, error) {
	var l recoveryLedger
	err := readJSON(s.recoveryPath(), &l, true)
	if errors.Is(err, os.ErrNotExist) {
		return recoveryLedger{Version: 1}, nil
	}
	invalid := errors.New("invalid private recovery history")
	if err != nil {
		return l, errors.New("cannot read private recovery history")
	}
	if l.Version != 1 {
		return l, invalid
	}
	// Only permit attestations for a verified backup of the exact entry, project and bytes.
	known := make(map[[3]string]bool, len(l.Drills))
	for _, d := range l.Drills {
		known[[3]string{d.Entry, d.Project, d.SHA256}] = false
	}
	for _, v := range l.Verifications {
		r := v.Receipt
		if !r.valid() || !nativetree.Digest(r.SHA256) || !recoveryTime(r.VerifiedAt) || !recoveryLabel(r.SourceLabel) || len(v.Entries) == 0 || len(v.Entries) > len(r.Projects) {
			return l, invalid
		}
		if r.OperatorBackupAt != "" && (r.Kind != "backup" || !recoveryTime(r.OperatorBackupAt)) {
			return l, invalid
		}
		for id, p := range v.Entries {
			if !validEntryID(id) || !slices.Contains(r.Projects, p) {
				return l, invalid
			}
			if len(known) != 0 && r.Kind == "backup" {
				k := [3]string{id, p, r.SHA256}
				if _, requested := known[k]; requested {
					known[k] = true
				}
			}
		}
	}
	for _, d := range l.Drills {
		if !known[[3]string{d.Entry, d.Project, d.SHA256}] || !recoveryTime(d.AttestedAt) {
			return l, invalid
		}
	}
	for _, o := range l.Owners {
		r := nativerecovery.RegistryRow{ID: o.Project, Owner: o.Owner, Phase: o.Phase, Generation: o.Generation, Destination: o.Destination}
		if !validEntryID(o.Entry) || !r.Valid() || !recoveryTime(o.ObservedAt) {
			return l, invalid
		}
	}
	return l, nil
}

// Fast fact for fresh enrollment guards; it never opens archive/key files,
// contacts peers or invokes Bay. Failed private reads must not mean absent.
func (s store) recoveryKnown(e entry) (bool, error) {
	if e.Kind != "bay" {
		return false, nil
	}
	l, err := s.readRecoveryLedger()
	if err != nil {
		return false, err
	}
	for i := len(l.Verifications) - 1; i >= 0; i-- {
		if l.Verifications[i].Entries[e.ID] == e.Bay {
			return true, nil
		}
	}
	for _, o := range l.Owners {
		if o.Entry == e.ID && o.Project == e.Bay {
			return true, nil
		}
	}
	p, err := s.peerEvidence(e)
	return p != nil, err
}

// recoveryHints classifies only rows which would otherwise display as fresh.
// A bad per-entry pin suppresses that row alone; a bad shared ledger prevents
// all fresh labels. Neither lookup exercises a peer or Bay.
func (s store) recoveryHints(entries []entry, phases map[string]string) (map[string]bool, error) {
	if phases == nil {
		return nil, nil
	}
	var pending map[string]int
	for i := range entries {
		e := &entries[i]
		if e.Kind != "bay" || e.Digest == "" {
			continue
		}
		if _, registered := phases[e.Bay]; registered {
			continue
		}
		if pending == nil {
			pending = make(map[string]int)
		}
		pending[e.ID] = i
	}
	if len(pending) == 0 {
		return nil, nil
	}
	l, err := s.readRecoveryLedger()
	if err != nil {
		return nil, err
	}
	var hints map[string]bool
	mark := func(id string) {
		if hints == nil {
			hints = make(map[string]bool)
		}
		hints[id] = true
		delete(pending, id)
	}
	history := func(id, project string) {
		if i, ok := pending[id]; ok && entries[i].Bay == project {
			mark(id)
		}
	}
	for _, v := range l.Verifications {
		for id, project := range v.Entries {
			history(id, project)
		}
	}
	for _, o := range l.Owners {
		history(o.Entry, o.Project)
	}
	for id, i := range pending {
		peer, err := s.peerEvidence(entries[i])
		if peer != nil || err != nil {
			mark(id)
		}
	}
	return hints, nil
}

func recoveryEntry(t *tree, id string) (entry, error) {
	i := t.index(id)
	if i < 0 || t.Entries[i].Kind != "bay" {
		return entry{}, errors.New("expected a current Bay entry ID")
	}
	return t.Entries[i], nil
}

func (s store) appendRecovery(targets map[string]string, update func(*recoveryLedger) error) error {
	return s.locked(func() error {
		t, err := s.load()
		if err != nil {
			return err
		}
		for id, project := range targets {
			e, err := recoveryEntry(&t, id)
			if err != nil || e.Bay != project {
				return errors.New("map target changed; no recovery evidence recorded")
			}
		}
		l, err := s.readRecoveryLedger()
		if err != nil {
			return err
		}
		if err = update(&l); err != nil {
			return err
		}
		return savePrivate(s.recoveryPath(), l)
	})
}

func (s store) attestDrill(e entry, sum string) (RecoveryDrill, error) {
	d := RecoveryDrill{Entry: e.ID, Project: e.Bay, SHA256: sum}
	err := s.appendRecovery(map[string]string{e.ID: e.Bay}, func(l *recoveryLedger) error {
		for i := len(l.Verifications) - 1; i >= 0; i-- {
			v := &l.Verifications[i]
			if v.Receipt.Kind == "backup" && v.Entries[e.ID] == e.Bay && v.Receipt.SHA256 == sum {
				d.AttestedAt = recoveryNow()
				l.Drills = append(l.Drills, d)
				return nil
			}
		}
		return errors.New("no verified backup matching this entry, project and archive SHA-256")
	})
	return d, err
}
