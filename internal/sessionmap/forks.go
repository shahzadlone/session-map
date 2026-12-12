package sessionmap

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/shahzadlone/session-map/internal/nativetree"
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
	if err := nativetree.CheckInventory(inv.Kind, inv.Destination, *prefix, inv.Projects); err != nil {
		return err
	}
	t, err := s.load()
	if err != nil {
		return err
	}
	t.Entries, err = t.indexed.Fork(t.Entries, *prefix, inv.Projects)
	if err != nil {
		return err
	}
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
