package sessionmap

import (
	"fmt"
	"strings"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepicker"
)

func (v *view) recoveryOverview(returning bool) {
	m := v.model
	const navigation = "j/k select | Enter details | Esc back"
	if returning {
		m.Panel(nativepicker.Overview, v.overviewTitle, navigation, v.overviewRows...)
		return
	}
	statuses, err := v.service.recoveryStatuses(v.tree.Entries)
	rows := make([]string, 0, len(v.tree.Entries))
	for _, e := range v.tree.Entries {
		state := e.Kind
		if e.Kind == "bay" {
			if st, ok := statuses[e.ID]; ok {
				state = st.State
			} else {
				state = "recovery unavailable"
			}
		}
		rows = append(rows, e.Name+" | "+state)
	}
	title := "Recovery overview"
	if err != nil {
		title += " | evidence unavailable"
	}
	if len(rows) == 0 {
		title += " | empty map"
	}
	v.overviewTitle, v.overviewRows = title, rows
	m.SelectPanelRow(0)
	m.Panel(nativepicker.Overview, title, navigation, rows...)
}

func (v *view) recoveryDetail(e entry) {
	s := v.service
	v.draft = pickerDraft{target: e}
	footer := "j/k scroll | Esc back"
	rows := []string{"Name: " + e.Name, "Entry ID: " + e.ID, "Kind: " + e.Kind, "Parent: " + displayParent(e.Parent)}
	if e.Kind != "bay" {
		rows = append(rows, "Bay recovery and checkpoint evidence do not apply to this entry.")
		b := v.bindings[e.ID]
		switch e.Kind {
		case "group":
			children := 0
			for _, item := range v.tree.Entries {
				if item.Parent == e.ID {
					children++
				}
			}
			rows = append(rows, fmt.Sprintf("%d direct children. Use o from the tree to inspect any entry, even in a collapsed group.", children))
		case "local":
			if !b.local() {
				rows = append(rows, "No local launch authorization.")
			} else {
				rows = append(rows, "Bound on this machine: unconfined local launch.")
				switch {
				case b.ThreadID != "":
					rows = append(rows, "Pinned OMP conversation: "+b.ThreadID)
				case b.Harness != "":
					rows = append(rows, "Pinned "+b.Harness+" conversation: "+b.HarnessID)
				default:
					rows = append(rows, "No exact conversation pinned. A command binding is not a conversation backup.")
				}
			}
		case "container":
			if c := b.Container; c != nil {
				rows = append(rows, "Approved container: "+c.containerID(), "Pinned named volume: "+c.Volume+" at "+c.Destination, "Binding snapshot, not a live storage check or backup.")
			} else {
				rows = append(rows, "No local container approval.")
			}
		}
		if e.Kind != "group" {
			rows = append(rows, "Return to the tree and press p for its local route and authorization boundary.")
		}
	} else {
		rows = append(rows, "Bay project: "+e.Bay)
		footer = "w record owner | Esc back | j/k scroll"
		cp, err := s.checkpointStatus(e)
		if err != nil {
			rows = append(rows, "Checkpoint unavailable: "+err.Error())
		} else {
			rows = append(rows, "Checkpoint: "+cp.Summary())
		}
		profile, err := s.profileStatus(e)
		if err != nil {
			rows = append(rows, "Profile unavailable: "+err.Error())
		} else {
			rows = append(rows, "Profile: "+profile.Summary())
		}
		r, err := s.recoveryStatus(e)
		if err != nil {
			rows = append(rows, "Recovery unavailable: "+err.Error())
		} else {
			var text strings.Builder
			if err := r.print(&text); err == nil {
				rows = append(rows, strings.Split(strings.TrimSuffix(text.String(), "\n"), "\n")...)
			}
			if r.Peer != nil && !r.Peer.ObservedAt.IsZero() {
				rows = append(rows, "Peer observation: "+r.Peer.ObservedAt.UTC().Format(time.RFC3339))
			}
		}
		rows = append(rows, "Operator actions", "w: Review recording the current local registry owner in the private history.", "Outside the picker use session-map --map '"+strings.ReplaceAll(s.path, "'", "'\\''")+"' followed by one of these arguments. Replace uppercase placeholders with your reviewed local inputs:",
			"recovery verify --key KEY "+e.ID+" ARCHIVE", "recovery attest-drill --sha256 DIGEST "+e.ID+" (only after a real restore drill)",
			"peer inspect "+e.ID+" (explicit network inspection)", "peer attach "+e.ID+" (guarded live peer only)",
			"transfer plan backup --projects "+e.Bay+" --archive ARCHIVE --key-file FILE",
			"For prepare-move add --owner DEST_OWNER; for accept-move also add --map-out NEW_MAP. For restore add --fork-prefix PREFIX --map-out NEW_MAP; for fork add --fork NEW_ID --map-out NEW_MAP.",
			"Read the plan; apply only the chosen operation with its exact flags and --confirm SHA. A recipe creates a fresh project, not a restore.")
	}
	v.model.Panel(nativepicker.Detail, "Recovery / checkpoint", footer, rows...)
}
