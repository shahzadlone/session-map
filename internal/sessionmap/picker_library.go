package sessionmap

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"

	"github.com/shahzadlone/session-map/internal/nativeapp"
	"github.com/shahzadlone/session-map/internal/nativepicker"
)

type pickerDraft struct {
	op              nativepicker.Effect
	target          entry
	prompts, values []string
	cmd             string
	args            []string
	digest          string
}

func (v *view) reload() error {
	s := v.service
	var t tree
	var b map[string]binding
	err := s.locked(func() error {
		var err error
		if t, err = s.load(); err != nil {
			return err
		}
		b, err = s.bindings()
		return err
	})
	if err != nil {
		return err
	}
	fresh, err := newView(&t, b)
	if err != nil {
		return err
	}
	v.model, v.tree, v.bindings = fresh.model, &t, b
	v.draft = pickerDraft{}
	v.overviewTitle, v.overviewRows = "", nil
	v.refresh()
	return nil
}

// Dispatch is the normal Vive mutation transaction. Compare the reviewed
// snapshot after its locked Load, before Edit can stage private revocations.
func (v *view) applyEdit(d pickerDraft) error {
	x := invocation{store: v.service, cmd: d.cmd, args: d.args, out: io.Discard}
	defer x.close()
	return nativeapp.Dispatch(d.cmd, d.args, func(op nativeapp.Operation, verb nativeapp.Verb) (uint64, error) {
		n, err := x.effect(op, verb)
		if op == nativeapp.Load && err == nil {
			if x.lock == nil || !slices.Equal(x.tree.Entries, v.tree.Entries) {
				return 0, errors.New("map changed since display; review again")
			}
			if d.op == nativepicker.Remove {
				current, err := x.store.bindings()
				if err != nil {
					return 0, err
				}
				if !reflect.DeepEqual(current[d.target.ID], v.bindings[d.target.ID]) {
					return 0, errors.New("entry authorization changed since display")
				}
			}
		}
		return n, err
	})
}

const parentPrompt = "Parent group number (empty = root)"

func (v *view) libraryEffect(op nativepicker.Effect, selected entry, mode byte) error {
	m := v.model
	switch op {
	case nativepicker.Library:
		v.draft = pickerDraft{}
		m.Panel(nativepicker.LibraryMenu, "Library tools", "Esc back | arrows scroll", "g: Add group", "l: Add local entry (unbound)", "b: Add Bay entry (reference only)", "r: Rename selected entry", "p: Reparent selected entry", "t: Order selected entry among siblings", "d: Remove leaf or empty group", "i: Review a local portable map", "a: Review mappings from local Bay registry", "o: Recovery overview (whole library)", "c: Recovery and checkpoint details", "Browse keys: p plan, f focus, n fresh, r refresh, / filter")
	case nativepicker.ListRecovery:
		v.recoveryOverview(mode == nativepicker.Detail)
	case nativepicker.InspectEntry:
		if mode == nativepicker.Overview {
			selected = v.tree.Entries[m.PanelCursor()]
		}
		if selected.ID == "" {
			return errors.New("no entry selected")
		}
		m.ReturnToOverview(mode == nativepicker.Overview)
		v.recoveryDetail(selected)
	case nativepicker.FreshBlocked:
		return errors.New("fresh enrollment blocked by recovery history or unreadable private evidence; inspect recovery details")
	case nativepicker.RecordOwner:
		t := v.draft.target
		if t.Kind != "bay" {
			return errors.New("recording a local Bay owner requires a Bay entry")
		}
		v.draft.op = op
		m.Panel(nativepicker.ReviewEdit, "Record local owner?", "j/k scroll | y at end: record | Esc cancel", "Entry: "+t.ID, "Bay: "+t.Bay, "Recheck the local Bay registry and append a private historical observation. No ownership change or launch.")
	case nativepicker.InputOverflow:
		return errors.New("field exceeds 4096 bytes; nothing applied")
	case nativepicker.NextField:
		d := &v.draft
		d.values = append(d.values, m.FieldValue())
		return v.nextPrompt()
	case nativepicker.ApplyReview:
		d := v.draft
		if d.op == nativepicker.RecordOwner {
			o, err := v.service.recordOwner(d.target)
			if err != nil {
				return err
			}
			m.Panel(nativepicker.Result, "Owner observation saved", "Esc back", "Bay: "+o.Project, fmt.Sprintf("Owner: %s | generation %d | %s", o.Owner, o.Generation, o.ObservedAt))
			return nil
		}
		if d.op == nativepicker.ImportMap {
			if _, err := v.service.applyImport(d.values[0], d.digest); err != nil {
				return err
			}
		} else if d.op == nativepicker.ImportBay {
			if _, err := v.service.applyBayImport(d.args[0], d.digest); err != nil {
				return err
			}
		} else if err := v.applyEdit(d); err != nil {
			return err
		}
		if err := v.reload(); err != nil {
			return fmt.Errorf("saved, but could not reload library: %w", err)
		}
		v.model.Panel(nativepicker.Result, "Library updated", "Esc back", "Map saved. No session launched or enrolled.")
	default:
		d := pickerDraft{op: op, target: selected}
		switch op {
		case nativepicker.ImportMap:
			d.prompts = []string{"Local portable map file"}
		case nativepicker.ImportBay:
			d.prompts = []string{parentPrompt}
		case nativepicker.AddGroup, nativepicker.AddLocal:
			d.prompts = []string{"Display name", parentPrompt}
		case nativepicker.AddBay:
			d.prompts = []string{"Display name", "Bay project ID", parentPrompt}
		case nativepicker.Rename:
			d.prompts = []string{"New display name"}
		case nativepicker.Reparent:
			d.prompts = []string{parentPrompt}
		case nativepicker.Order:
			d.prompts = []string{"Sibling rank (1..65535 or auto)"}
		case nativepicker.Remove:
		default:
			return errors.New("unknown library request")
		}
		if (op == nativepicker.Rename || op == nativepicker.Reparent || op == nativepicker.Remove || op == nativepicker.Order) && selected.ID == "" {
			return errors.New("no entry selected")
		}
		v.draft = d
		return v.nextPrompt()
	}
	return nil
}

func (v *view) nextPrompt() error {
	d := &v.draft
	if len(d.values) < len(d.prompts) {
		prompt := d.prompts[len(d.values)]
		rows := []string{prompt}
		if prompt == parentPrompt {
			for i, e := range v.tree.Entries {
				if e.Kind == "group" && (e.ID != d.target.ID || d.op != nativepicker.Reparent) {
					rows = append(rows, fmt.Sprintf("%d: %s [%s]", i+1, e.Name, e.ID))
				}
			}
		}
		v.model.Panel(nativepicker.Form, "Library form", "Enter next | Esc cancel | arrows scroll", rows...)
		return nil
	}
	rows := []string{}
	t := d.target
	switch d.op {
	case nativepicker.ImportMap, nativepicker.ImportBay:
		var report importMapReview
		var err error
		source := d.values[0]
		if d.op == nativepicker.ImportBay {
			parent, choiceErr := v.groupChoice(source)
			if choiceErr != nil {
				return choiceErr
			}
			d.args = []string{parent}
			source = "local Bay registry | parent: " + displayParent(parent)
			// Do not infer a host, recipe or approval from inventory names.
			report, err = v.service.reviewBayImport(parent)
		} else {
			report, err = v.service.reviewImport(source)
		}
		if err != nil {
			return err
		}
		d.digest = report.Digest
		rows = append(rows, "Source: "+source, "Review SHA256: "+d.digest)
		for _, r := range report.Entries {
			rows = append(rows, r.Action+" "+r.Kind+" "+strconv.Quote(r.Name), "ID: "+r.ID+" | parent: "+displayParent(r.Parent))
			if r.Order != 0 {
				rows = append(rows, fmt.Sprintf("Sibling rank: %d", r.Order))
			}
			if r.Bay != "" {
				rows = append(rows, "Bay: "+r.Bay)
			}
			if r.Digest != "" {
				rows = append(rows, "Repo: "+r.Repo, "Recipe SHA256: "+r.Digest)
			}
		}
	case nativepicker.Remove, nativepicker.Rename, nativepicker.Reparent, nativepicker.Order:
		rows = append(rows, "Selected: "+t.Kind+" "+strconv.Quote(t.Name), "Entry: "+t.ID, "Current parent: "+displayParent(t.Parent))
		if t.Bay != "" {
			rows = append(rows, "Bay: "+t.Bay)
		}
		d.args = []string{t.ID}
		switch d.op {
		case nativepicker.Order:
			d.cmd = "order"
			d.args = append(d.args, d.values[0])
			oldRank := "auto"
			if t.Order != 0 {
				oldRank = strconv.Itoa(int(t.Order))
			}
			rows = append(rows, "Current rank: "+oldRank, "New rank: "+d.values[0])
		case nativepicker.Remove:
			d.cmd = "remove"
			rows = append(rows, "Remove entry and revoke its local launch authorization. This does not delete its project or workspace.")
		case nativepicker.Rename:
			d.cmd = "rename"
			d.args = append(d.args, d.values[0])
			rows = append(rows, "Rename to: "+strconv.Quote(d.values[0]))
		case nativepicker.Reparent:
			d.cmd = "reparent"
			p, err := v.groupChoice(d.values[0])
			if err != nil {
				return err
			}
			if p != "" {
				d.args = append(d.args, p)
			}
			rows = append(rows, "Move to: "+displayParent(p))
		}
	default:
		kind := "group"
		if d.op == nativepicker.AddLocal {
			kind = "local"
		}
		if d.op == nativepicker.AddBay {
			kind = "bay"
		}
		parent, err := v.groupChoice(d.values[len(d.values)-1])
		if err != nil {
			return err
		}
		d.cmd = "add"
		if parent != "" {
			d.args = []string{"--parent", parent}
		}
		d.args = append(d.args, kind, d.values[0])
		rows = append(rows, "Add "+kind+": "+strconv.Quote(d.values[0]), "Parent: "+displayParent(parent))
		if kind == "bay" {
			d.args = append(d.args, d.values[1])
			rows = append(rows, "Bay ID: "+d.values[1])
		}
	}
	v.model.Panel(nativepicker.ReviewEdit, "Review library change", "Esc back | y at end: apply | arrows or PgDn/PgUp", rows...)
	return nil
}

func displayParent(id string) string {
	if id == "" {
		return "root"
	}
	return id
}
func (v *view) groupChoice(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > len(v.tree.Entries) || v.tree.Entries[n-1].Kind != "group" {
		return "", errors.New("select a listed group number or leave empty for root")
	}
	return v.tree.Entries[n-1].ID, nil
}
