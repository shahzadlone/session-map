package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/shahzadlone/session-map/internal/viveplan"
)

// A preview is an observation, never an execution ticket. Do not serialize
// command lines, host paths, conversation IDs or a backend's raw diagnostics.
type routePlan struct {
	Version    int       `json:"version"`
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Boundary   string    `json:"boundary"`
	Action     string    `json:"action"`
	Reason     string    `json:"reason"`
	Source     string    `json:"source"`
	ObservedAt time.Time `json:"observed_at"`
	code       int
}

// A phase in the registry alone is not proof of a live guest or even a disk.
// Ask Bay about this project, not its 49 neighbors. A blocked ownership or
// profile check must win over a running/stopped native state.
func bayObservation(e entry) (state int, source, reason string) {
	phases, err := bayPhases()
	if err != nil {
		return viveplan.StateUnknown, "bay list", "Registry unavailable; ownership and disk state are unknown."
	}
	if _, ok := phases[e.Bay]; !ok {
		if e.Digest != "" {
			return viveplan.StateRecipeOnly, "bay list", "No registered project. The pinned recipe creates a new checkout; it cannot restore work."
		}
		return viveplan.StateAbsent, "bay list", "Not enrolled here and no pinned recipe. Locate a backup or the owning host."
	}
	var obs struct {
		Version                       int
		ID, Decision, Reason, Runtime string
	}
	const src = "bay plan"
	if err := bayJSON(&obs, "plan", "--json", e.Bay); err != nil || obs.Version != 1 || obs.ID != e.Bay {
		return viveplan.StateUnverified, src, "Registered, but Bay could not verify this project's current runtime and owner."
	}
	// Translate Bay's protocol vocabulary, not its policy. Vive reconciles
	// independent observations; contradictory pairs must not authorize opening.
	rt := viveplan.RuntimeUnknown
	switch obs.Runtime {
	case "running":
		rt = viveplan.RuntimeRunning
	case "stopped":
		rt = viveplan.RuntimeStopped
	case "missing":
		rt = viveplan.RuntimeMissing
	}
	auth := viveplan.DecisionUnknown
	switch obs.Decision {
	case "attach_or_start_guest_entry":
		auth = viveplan.DecisionAttach
	case "cold_open":
		auth = viveplan.DecisionCold
	case "blocked":
		auth = viveplan.DecisionBlocked
		if obs.Reason == "disk missing; restore a verified backup" {
			auth = viveplan.DecisionMissing
		}
	}
	state = viveplan.ObserveBay(rt, auth)
	switch state {
	case viveplan.StateRunning:
		reason = "The guest is running. Bay attaches or starts its configured entry; this is not agent activity status."
	case viveplan.StateStopped:
		reason = "Open the existing disk with its configured entry. No new checkout."
	case viveplan.StateMissingDisk:
		reason = "Registered disk is missing. Restore a verified backup; do not enroll over it."
	default:
		reason = "Bay has not approved opening this runtime; check ownership, profile and disk on the owning host."
	}
	return state, src, reason
}

func (s store) planEntry(e entry, b binding) routePlan {
	p := routePlan{Version: 1, ID: e.ID, Name: e.Name, Boundary: e.Kind, Source: "map", Reason: "Groups are navigation only."}
	kind, state, approved := 0, viveplan.StateUnknown, false
	switch e.Kind {
	case "local":
		kind, approved = viveplan.KindLocal, b.local()
		p.Boundary, p.Source, p.Reason = "local-unconfined", "machine binding", "No local launch approval for this map path and entry."
		if approved {
			p.Reason = "The approved command runs as your host user, outside any sandbox."
		}
		if approved && b.ThreadID != "" {
			if err := checkThreadBinding(b); err != nil {
				approved = false
				p.Reason = "The approved conversation no longer matches this checkout. Refusing to substitute another."
			} else {
				p.Reason = "The pinned OMP conversation was found. Open checks for another writer before launching as your host user."
			}
		}
	case "container":
		kind, approved = viveplan.KindContainer, b.Container != nil
		p.Boundary, p.Source, p.Reason = "rootless-container", "machine binding", "No rootless container is approved on this machine."
		if approved {
			p.Reason = "Inspect the pinned container and storage before launch. Rootless containers share the host kernel."
		}
	case "bay":
		kind = viveplan.KindBay
		state, p.Source, p.Reason = bayObservation(e)
		if state == viveplan.StateRecipeOnly && !b.Recipe.matches(e) {
			p.Reason += " Machine approval is required."
		}
	}
	p.code = viveplan.Decide(kind, state, approved)
	p.Action = [...]string{
		viveplan.Refuse: "refuse", viveplan.LaunchLocal: "local-launch",
		viveplan.AttachBay: "attach", viveplan.ResumeBay: "resume",
		viveplan.OfferFresh: "fresh-enrollment-available", viveplan.RequireRestore: "restore-required",
		viveplan.InspectContainer: "inspect-required",
	}[p.code]
	p.ObservedAt = time.Now().UTC()
	return p
}

func (s store) plan(id string) (routePlan, error) {
	t, err := s.load()
	if err != nil {
		return routePlan{}, err
	}
	i := t.index(id)
	if i < 0 {
		return routePlan{}, errors.New("entry not found")
	}
	b, err := s.bindings()
	if err != nil {
		return routePlan{}, err
	}
	return s.planEntry(t.Entries[i], b[id]), nil
}

func (s store) planCommand(args []string, out io.Writer) error {
	asJSON := len(args) == 2 && (args[0] == "--json" || args[1] == "--json")
	if len(args) != 1 && !asJSON {
		return errors.New("usage: plan ENTRY [--json]")
	}
	id := args[0]
	if id == "--json" && asJSON {
		id = args[1]
	}
	p, err := s.plan(id)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(out).Encode(p)
	}
	_, err = fmt.Fprintf(out, "%s  ·  %s  ·  %s\n%s\nSource: %s at %s\n", p.Name, p.Boundary, p.Action, p.Reason, p.Source, p.ObservedAt.Format(time.RFC3339))
	return err
}
