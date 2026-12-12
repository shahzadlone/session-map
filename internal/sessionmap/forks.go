package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Print a new portable tree, never mutate the source or consult host approvals.
// The operator supplies the inventory from bay verify; it is routing data, not
// authorization or evidence that the target registry has imported the archive.
func (s store) forkMap(args []string, out io.Writer) error {
	f := flags("fork-map")
	prefix := f.String("prefix", "", "same prefix used for bay import --fork-prefix")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || *prefix == "" {
		return errors.New("usage: fork-map --prefix PREFIX INVENTORY.json")
	}
	var inv struct {
		Kind        string   `json:"kind"`
		Destination string   `json:"destination_owner,omitempty"`
		Projects    []string `json:"projects"`
	}
	if err := readJSON(f.Arg(0), &inv, false); err != nil {
		return err
	}
	if inv.Kind != "backup" || inv.Destination != "" || len(inv.Projects) == 0 || len(inv.Projects) > 256 {
		return errors.New("expected a backup inventory from bay verify; moves keep their original project IDs")
	}
	ids := make(map[string]bool, len(inv.Projects))
	for _, id := range inv.Projects {
		if !slug.MatchString(id) || ids[id] || !slug.MatchString(*prefix+id) {
			return fmt.Errorf("invalid, duplicate or oversized fork ID for %q", id)
		}
		ids[id] = true
	}
	for _, id := range inv.Projects {
		if ids[*prefix+id] {
			return errors.New("fork ID collides with a source project")
		}
	}
	t, err := s.load()
	if err != nil {
		return err
	}
	parents := make(map[string]string)
	for _, e := range t.Entries {
		if e.Kind == "group" {
			parents[e.ID] = e.Parent
		}
	}
	keep := make(map[string]bool)
	for _, e := range t.Entries {
		if e.Kind == "bay" && ids[e.Bay] {
			keep[e.ID] = true
			for p := e.Parent; p != "" && !keep[p]; p = parents[p] {
				keep[p] = true
			}
		}
	}
	if len(keep) == 0 {
		return errors.New("no Bay entry in this map matches the backup")
	}
	entries := t.Entries[:0]
	for _, e := range t.Entries {
		if keep[e.ID] {
			if e.Kind == "bay" {
				e.Bay, e.Repo, e.Digest = *prefix+e.Bay, "", ""
			}
			entries = append(entries, e)
		}
	}
	t.Entries = entries
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if len(b)+1 > maxBytes {
		return errors.New("result exceeds map size limit")
	}
	_, err = out.Write(append(b, '\n'))
	return err
}
