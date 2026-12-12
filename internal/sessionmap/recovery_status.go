package sessionmap

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/shahzadlone/session-map/internal/nativerecovery"
)

type RecoveryStatus struct {
	ConflictingMoveDestinations bool             `json:"conflicting_move_destinations,omitempty"`
	Entry                       string           `json:"entry"`
	Project                     string           `json:"project"`
	Name                        string           `json:"name"`
	State                       string           `json:"state"`
	Guidance                    string           `json:"guidance"`
	Action                      string           `json:"suggested_action"`
	Owner                       string           `json:"local_registry_owner,omitempty"`
	Generation                  uint64           `json:"local_generation,omitempty"`
	Phase                       string           `json:"local_phase,omitempty"`
	Destination                 string           `json:"local_move_destination,omitempty"`
	Backup                      *RecoveryReceipt `json:"last_verified_backup,omitempty"`
	Move                        *RecoveryReceipt `json:"last_verified_move,omitempty"`
	Drill                       *RecoveryDrill   `json:"last_operator_attested_restore_drill,omitempty"`
	DrillMatchesBackup          bool             `json:"drill_matches_last_verified_backup"`
	LastOwner                   *RecoveryOwner   `json:"last_recorded_owner,omitempty"`
	Peer                        *peerObservation `json:"peer_evidence,omitempty"`
}

var recoveryDescriptions = [...]struct{ state, action, guidance string }{
	0:  {"unknown", "inspect", "Local evidence is unavailable, inconsistent or insufficient. Inspect Bay on the owning host."},
	2:  {"local-running", "attach", "Bay permits attachment to the running guest here. This is not proof of an active agent."},
	3:  {"local-stopped", "resume", "Bay permits opening the existing stopped disk here. This does not replay an interrupted turn."},
	4:  {"missing-disk", "locate-backup", "The registered disk is missing. Locate and verify a backup; do not enroll over it."},
	5:  {"moving", "inspect", "The local registration is retiring. Reconcile it in Bay; do not open or enroll."},
	6:  {"retired", "inspect", "The local writer is retired. No destination import is established."},
	7:  {"elsewhere", "inspect-destination", "The local writer retired to a destination owner. Confirm the handoff there; no import or running guest is implied."},
	8:  {"blocked", "inspect", "Bay has blocked this registration. Inspect the owning registry before recovery."},
	9:  {"backup-only", "review-fork", "No usable local disk. A full backup was verified previously; locate its bytes and key and review a transfer fork."},
	10: {"move-recorded", "inspect-destination", "A destination-bound move was verified previously. Confirm the receiving registry; a move cannot be forked."},
	11: {"fresh-only", "review-enrollment", "Only a recipe is mapped here. Fresh enrollment creates a new checkout, not recovered work."},
	12: {"conflict", "inspect", "Local, handoff or peer evidence disagrees. Reconcile ownership on the relevant hosts before any action."},
	13: {"elsewhere", "inspect-peer", "The approved peer previously reported this project. Refresh the peer before relying on that observation."},
	14: {"peer-unconfirmed", "inspect-peer", "A peer is pinned, but its project is not confirmed. Explicitly inspect the peer; no remote contact was made."},
}

func recoveryRegistry() map[string]nativerecovery.RegistryRow {
	if !bayRegistryReady("") {
		return nil
	}
	var rows []nativerecovery.RegistryRow
	if err := bayJSON(&rows, "list", "--json"); err != nil || rows == nil {
		return nil
	}
	index := make(map[string]nativerecovery.RegistryRow, len(rows))
	var owner string
	for _, r := range rows {
		if _, dup := index[r.ID]; dup || !r.Valid() || (owner != "" && owner != r.Owner) {
			return nil
		}
		owner = r.Owner
		index[r.ID] = r
	}
	return index
}
func localRecovery(e entry, registry map[string]nativerecovery.RegistryRow) (uint64, nativerecovery.RegistryRow) {
	if registry == nil {
		return 0, nativerecovery.RegistryRow{}
	}
	r, ok := registry[e.Bay]
	if !ok {
		return 1, r
	}
	if !bayPlanReady(e.Bay, r.Profile) {
		return 0, r
	}
	var p nativerecovery.Plan
	if err := bayJSON(&p, "plan", "--json", e.Bay); err != nil {
		return 0, r
	}
	return nativerecovery.Local(r, p), r
}

func (s store) recoveryStatuses(entries []entry) (map[string]RecoveryStatus, error) {
	return s.recoveryReports(entries, false)
}

// Called only from the open policy. Check local private history before probing;
// an empty state means there was no historical constraint to reconcile.
func (s store) recoveryVeto(e entry) (bool, error) {
	if e.Kind != "bay" {
		return false, nil
	}
	m, err := s.recoveryReports([]entry{e}, true)
	if err != nil {
		return true, err
	}
	state := m[e.ID].State
	return state != "" && state != "local-running" && state != "local-stopped", nil
}
func (s store) recoveryReports(entries []entry, onlyWithHistory bool) (map[string]RecoveryStatus, error) {
	statuses := make(map[string]RecoveryStatus)
	for _, e := range entries {
		if e.Kind == "bay" {
			statuses[e.ID] = RecoveryStatus{Entry: e.ID, Project: e.Bay, Name: e.Name}
		}
	}
	if len(statuses) == 0 {
		return statuses, nil
	}
	ledger, err := s.readRecoveryLedger()
	if err != nil {
		return nil, err
	}
	for i := range ledger.Verifications {
		v := &ledger.Verifications[i]
		for id, project := range v.Entries {
			q, ok := statuses[id]
			if !ok || q.Project != project {
				continue
			}
			if v.Receipt.Kind == "backup" {
				q.Backup = &v.Receipt
			} else {
				if q.Move != nil && q.Move.Destination != v.Receipt.Destination {
					q.ConflictingMoveDestinations = true
				}
				q.Move = &v.Receipt
			}
			statuses[id] = q
		}
	}
	for i := range ledger.Drills {
		d := &ledger.Drills[i]
		if q, ok := statuses[d.Entry]; ok && q.Project == d.Project {
			q.Drill = d
			q.DrillMatchesBackup = q.Backup != nil && q.Backup.SHA256 == d.SHA256
			statuses[d.Entry] = q
		}
	}
	for i := range ledger.Owners {
		o := &ledger.Owners[i]
		if q, ok := statuses[o.Entry]; ok && q.Project == o.Project {
			q.LastOwner = o
			statuses[o.Entry] = q
		}
	}
	var registry map[string]nativerecovery.RegistryRow
	probed := false
	for _, e := range entries {
		if e.Kind != "bay" {
			continue
		}
		q := statuses[e.ID]
		q.Peer, err = s.peerEvidence(e)
		if err != nil {
			return nil, err
		}
		if onlyWithHistory && q.Backup == nil && q.Move == nil && q.LastOwner == nil && q.Peer == nil {
			continue
		}
		if !probed {
			registry = recoveryRegistry()
			probed = true
		}
		here, row := localRecovery(e, registry)
		if here > 1 {
			q.Owner = row.Owner
			q.Generation = row.Generation
			q.Phase = row.Phase
			q.Destination = row.Destination
		}
		var peer, peerGen uint64
		var peerOwner, movedTo string
		if q.Peer != nil {
			peer = 2
			peerOwner = q.Peer.Owner
			peerGen = q.Peer.Generation
			if q.Peer.State == "running-observed" || q.Peer.State == "stopped-observed" {
				peer = 1
			} else if q.Peer.State == "pin-mismatch" {
				peer = 3
			}
		}
		if q.Move != nil && !q.ConflictingMoveDestinations {
			movedTo = q.Move.Destination
		}
		state := nativerecovery.Classify(here, q.Backup != nil, e.Digest != "", q.Move != nil, peer, q.Owner, q.Destination, movedTo, peerOwner, q.Generation, peerGen)
		if o := q.LastOwner; o != nil {
			state = nativerecovery.Historical(state, o.Owner, o.Phase, o.Destination, q.Owner, movedTo, o.Generation, q.Generation)
		}
		d := recoveryDescriptions[state]
		q.State, q.Action, q.Guidance = d.state, d.action, d.guidance
		if state == 0 && row.ID == e.Bay {
			q.Guidance = "The local registry lists this ID, but its owner, phase and usable disk could not be confirmed together. Inspect Bay before opening."
		}
		statuses[e.ID] = q
	}
	return statuses, nil
}
func (s store) recoveryStatus(e entry) (RecoveryStatus, error) {
	if e.Kind != "bay" {
		return RecoveryStatus{}, errors.New("recovery status requires a Bay entry")
	}
	t, err := s.load()
	if err != nil {
		return RecoveryStatus{}, err
	}
	current, err := recoveryEntry(&t, e.ID)
	if err != nil || current.Bay != e.Bay {
		return RecoveryStatus{}, errors.New("selected Bay recovery target changed; refresh the map")
	}
	e = current
	q, err := s.recoveryStatuses([]entry{e})
	return q[e.ID], err
}
func (s store) recordOwner(e entry) (RecoveryOwner, error) {
	q, err := s.recoveryStatus(e)
	if err != nil {
		return RecoveryOwner{}, err
	}
	if q.Owner == "" || q.State == "conflict" {
		return RecoveryOwner{}, errors.New("no consistent local Bay owner observation to record")
	}
	o := RecoveryOwner{Entry: e.ID, Project: e.Bay, Owner: q.Owner, Generation: q.Generation, Phase: q.Phase, Destination: q.Destination, ObservedAt: recoveryNow()}
	err = s.appendRecovery(map[string]string{e.ID: e.Bay}, func(l *recoveryLedger) error {
		for i := len(l.Owners) - 1; i >= 0; i-- {
			previous := &l.Owners[i]
			if previous.Entry == e.ID && previous.Project == e.Bay {
				if q.LastOwner == nil || *q.LastOwner != *previous {
					return errors.New("owner observation changed during review; inspect again")
				}
				break
			}
		}
		l.Owners = append(l.Owners, o)
		return nil
	})
	return o, err
}

func (q RecoveryStatus) print(out io.Writer) error {
	// Names come from validated map rows, all Bay fields below from allowlists.
	if _, err := fmt.Fprintf(out, "%s [%s] · %s · %s\n  %s\n  Suggested action: %s\n", q.Name, q.Entry, q.Project, q.State, q.Guidance, q.Action); err != nil {
		return err
	}
	if q.Owner != "" {
		if _, err := fmt.Fprintf(out, "  Local registry: owner %s generation %d (%s); handoff destination %s\n", q.Owner, q.Generation, q.Phase, orUnknown(q.Destination)); err != nil {
			return err
		}
	}
	if q.Peer != nil {
		observed := "not yet observed"
		if !q.Peer.ObservedAt.IsZero() {
			observed = q.Peer.ObservedAt.UTC().Format(time.RFC3339)
		}
		if _, err := fmt.Fprintf(out, "  Peer pin: %s, owner %s generation %d; %s (%s; not a live probe)\n", q.Peer.Host, q.Peer.Owner, q.Peer.Generation, q.Peer.State, observed); err != nil {
			return err
		}
	}
	for _, r := range []*RecoveryReceipt{q.Backup, q.Move} {
		if r == nil {
			continue
		}
		if _, err := fmt.Fprintf(out, "  Last verified %s: %s · SHA-256 %s\n", r.Kind, r.VerifiedAt, r.SHA256); err != nil {
			return err
		}
		if r.Kind == "backup" {
			age := "unknown (Bay verify does not report backup creation time)"
			if r.OperatorBackupAt != "" {
				t, _ := time.Parse(time.RFC3339Nano, r.OperatorBackupAt)
				age = fmt.Sprintf("%s (operator-declared; %.1f days before now)", r.OperatorBackupAt, time.Since(t).Hours()/24)
			}
			if _, err := fmt.Fprintln(out, "    Backup creation:", age); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintln(out, "    Authenticated destination owner:", r.Destination); err != nil {
				return err
			}
		}
		if r.SourceLabel != "" {
			if _, err := fmt.Fprintln(out, "    Operator source label:", r.SourceLabel); err != nil {
				return err
			}
		}
	}
	if q.Backup == nil {
		if _, err := fmt.Fprintln(out, "  Full backup: none verified for this target"); err != nil {
			return err
		}
	}
	if q.Drill != nil {
		if _, err := fmt.Fprintf(out, "  Restore drill (operator attestation only): %s · SHA-256 %s · matches last verified backup: %t\n", q.Drill.AttestedAt, q.Drill.SHA256, q.DrillMatchesBackup); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(out, "  Restore drill: no operator attestation recorded"); err != nil {
			return err
		}
	}
	if q.LastOwner != nil {
		_, err := fmt.Fprintf(out, "  Historical local owner: %s generation %d (%s), recorded %s; destination %s\n", q.LastOwner.Owner, q.LastOwner.Generation, q.LastOwner.Phase, q.LastOwner.ObservedAt, orUnknown(q.LastOwner.Destination))
		return err
	}
	return nil
}
func orUnknown(s string) string {
	if s == "" {
		return "not reported"
	}
	return s
}
