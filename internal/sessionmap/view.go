package sessionmap

import (
	"fmt"
	"os"
	"strconv"

	"github.com/shahzadlone/session-map/internal/nativebay"
	"github.com/shahzadlone/session-map/internal/nativepicker"
)

type view struct {
	tree               *tree
	model              *nativepicker.Model
	bindings           map[string]binding
	phases             map[string]string
	missing            map[string]bool
	reviewOnly         map[string]bool
	historyUnavailable bool
	notice             nativepicker.Effect
	color              bool
	focusTarget        func(string) error
	previewPlan        func(string) (routePlan, error)

	initialize    func() error // Only for an absent default map.
	service       store
	draft         pickerDraft
	overviewTitle string
	overviewRows  []string
}

func newView(t *tree, b map[string]binding) (*view, error) {
	term := os.Getenv("TERM")
	m := nativepicker.New(len(t.Entries))
	slots := make(map[string]int, len(t.Entries))
	for i, e := range t.Entries {
		slots[e.ID] = i + 1
	}
	for i, e := range t.Entries {
		m.SetNode(i, slots[e.Parent], e.Name, e.Bay)
		m.SetRank(i, e.Order)
	}
	if err := m.Build(); err != nil {
		return nil, err
	}
	return &view{tree: t, model: m, bindings: b, color: os.Getenv("NO_COLOR") == "" && term != "" && term != "dumb"}, nil
}
func (v *view) refresh() {
	defer v.observeDisplay()
	v.phases, v.missing = nil, nil
	var report struct {
		Version int      `json:"version"`
		Missing []string `json:"missing"`
	}
	ok := nativebay.Inventory(func(op nativebay.Operation, i uint64) (uint64, error) {
		switch op {
		case nativebay.NextBay:
			for ; i < uint64(len(v.tree.Entries)); i++ {
				if v.tree.Entries[i].Kind == "bay" {
					return i + 1, nil
				}
			}
		case nativebay.ListRegistry:
			var err error
			v.phases, _, err = bayPhases("")
			return 1, err
		case nativebay.Registered:
			if _, ok := v.phases[v.tree.Entries[i-1].Bay]; ok {
				return 1, nil
			}
		case nativebay.Doctor:
			if !bayRuntimeReady(bayRegistryRoot()) {
				return 0, nil
			}
			err := bayJSON(&report, "doctor")
			return uint64(report.Version), err
		case nativebay.ApplyMissing:
			v.missing = make(map[string]bool, len(report.Missing))
			for _, id := range report.Missing {
				v.missing[id] = true
			}
			return 1, nil
		}
		return 0, nil
	})
	if !ok {
		v.phases, v.missing = nil, nil
	}
	var err error
	v.reviewOnly, err = v.service.recoveryHints(v.tree.Entries, v.phases)
	v.historyUnavailable = err != nil
}
func (v *view) observeDisplay() {
	v.model.BeginObservations()
	for i, e := range v.tree.Entries {
		v.model.Observe(i, v.facts(e), e.ID, e.Bay, v.phases[e.Bay])
	}
}
func (v *view) row(i int) (entry, int, bool) {
	index, depth, expanded := v.model.Row(i)
	return v.tree.Entries[index], depth, expanded
}

func (v *view) freshSelection() bool { return v.model.Mode() == nativepicker.Fresh }

// Bindings and Bay probes are host observations, not launch permissions.
// The native state machine consumes them and gates both confirmation modes.
func (v *view) facts(e entry) int {
	switch e.Kind {
	case "local":
		if v.bindings[e.ID].local() {
			return nativepicker.Local | nativepicker.Bound
		}
		return nativepicker.Local
	case "container":
		if v.bindings[e.ID].Container != nil {
			return nativepicker.Container | nativepicker.Bound
		}
		return nativepicker.Container
	case "bay":
		f := nativepicker.Bay
		if e.Digest != "" {
			f |= nativepicker.Pinned
		}
		if v.reviewOnly[e.ID] || v.historyUnavailable {
			f |= nativepicker.RecoveryHistory
		}
		if v.phases != nil {
			f |= nativepicker.RegistryKnown
		}
		if v.phases[e.Bay] != "" {
			f |= nativepicker.Registered
		}
		if v.missing[e.Bay] {
			f |= nativepicker.Missing
		}
		if v.bindings[e.ID].Recipe.matches(e) {
			f |= nativepicker.RecipeAuthorized
		}
		return f
	default:
		return nativepicker.Group
	}
}

// Only effects cross back into the host. A selection is still rechecked by
// openSelection/enroll after the terminal has been restored.
func (v *view) key(k rune) (string, bool, error) {
	m := v.model
	mode := m.Mode()
	var e entry
	var facts int
	if m.Count() != 0 {
		e, _, _ = v.row(m.Cursor())
		if mode == nativepicker.Browse {
			facts = v.facts(e)
			if k == 'n' && e.Kind == "bay" {
				known, err := v.service.recoveryKnown(e)
				if known || err != nil {
					facts |= nativepicker.RecoveryHistory
				}
			}
		}
	}
	if mode == nativepicker.Browse {
		v.notice = nativepicker.Nothing
	}
	effect, err := m.Step(k, facts)
	if err != nil {
		return "", false, err
	}
	if mode != m.Mode() {
		switch m.Mode() {
		case nativepicker.Fresh:
			m.SetFields(e.Bay, e.Repo, e.Digest)
		case nativepicker.Confirm:
			bind := v.bindings[e.ID]
			if c := bind.Container; c != nil {
				m.SetFields(c.containerID(), strconv.QuoteToASCII(c.Volume), strconv.QuoteToASCII(c.Destination))
			} else {
				m.SetLocalReview(bind.Dir, bind.Argv)
			}
		}
	}
	switch effect {
	case nativepicker.Nothing:
	case nativepicker.Quit:
		return "", true, nil
	case nativepicker.Select:
		return e.ID, true, nil
	case nativepicker.Refresh:
		if err := v.reload(); err != nil {
			return "", false, err
		}
	case nativepicker.ShowPreview:
		p, err := v.previewPlan(e.ID)
		if err != nil {
			v.notice = effect
		} else {
			m.SetFields(p.Name, p.Boundary, p.Action, p.Reason, p.Source, p.ObservedAt.Format("15:04:05 UTC"))
			m.SetMode(nativepicker.Preview)
		}
	case nativepicker.Focus:
		if err := v.focusTarget(e.ID); err != nil {
			v.notice = effect
		} else {
			return "", true, nil
		}
	case nativepicker.Initialize:
		if err := v.initialize(); err != nil {
			m.SetFields(strconv.QuoteToASCII(err.Error()))
			v.notice = effect
		} else {
			v.initialize = nil
			v.notice = nativepicker.Nothing
			if err := v.reload(); err != nil {
				return "", false, err
			}
		}
	case nativepicker.InspectEntry, nativepicker.ListRecovery, nativepicker.ImportMap,
		nativepicker.AddGroup, nativepicker.AddLocal, nativepicker.AddBay, nativepicker.Rename,
		nativepicker.Reparent, nativepicker.Remove, nativepicker.NextField, nativepicker.ApplyReview,
		nativepicker.Library, nativepicker.InputOverflow, nativepicker.RecordOwner, nativepicker.FreshBlocked, nativepicker.Order, nativepicker.ImportBay:
		if err := v.libraryEffect(effect, e, mode); err != nil {
			v.model.Panel(nativepicker.Result, "Library request refused", "Esc back", err.Error(), "Refresh the library with r before retrying a stale review.")
		}
	case nativepicker.Refilter:
		return "", false, m.Filter()
	default:
		if effect < nativepicker.NeedPinned || effect > nativepicker.DiskMissing {
			return "", false, fmt.Errorf("unknown picker effect %d", effect)
		}
		v.notice = effect
	}
	return "", false, nil
}
