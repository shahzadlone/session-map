package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Only an absent default map gets onboarding. An explicit recovery path, a
// corrupt document, a denied read or a missing runtime is never an empty tree.
func (s store) browse(cmd string, args []string, out io.Writer, defaultMap bool) error {
	jsonList := cmd == "list" && len(args) == 1 && args[0] == "--json"
	if len(args) != 0 && !jsonList {
		return fmt.Errorf("invalid arguments for %s; see session-map --help", cmd)
	}
	t, err := s.load()
	if defaultMap && errors.Is(err, os.ErrNotExist) {
		if cmd == "list" {
			if jsonList {
				_, err = fmt.Fprintln(out, "[]")
			} else {
				_, err = fmt.Fprintf(out, "No default map at %q. Restore your saved map or run `session-map init` to start an empty one.\n", s.path)
			}
			return err
		}
		v := newView(&tree{1, []entry{}}, nil)
		v.initialize = func() error { return s.command("init", nil, out) }
		_, err = pick(v, os.Stdin, os.Stdout)
		return err
	}
	if err != nil {
		return err
	}
	b, err := s.bindings()
	if err != nil {
		return err
	}
	v := newView(&t, b)
	if cmd == "tui" {
		v.previewPlan = s.plan
		v.focusTarget = func(id string) error { return s.presenterCommand([]string{"focus", id}, io.Discard) }
		id, err := pick(v, os.Stdin, os.Stdout)
		if err != nil || id == "" {
			return err
		}
		if v.fresh {
			return s.enroll(t.Entries[t.index(id)], b[id].Recipe, out)
		}
		return s.openSelection(t.Entries[t.index(id)], b)
	}
	v.refresh()
	for _, e := range t.Entries {
		v.expanded[e.ID] = true
	}
	rows := v.rows()
	type listed struct {
		entry
		Status string `json:"status"`
	}
	if jsonList {
		all := make([]listed, 0, len(rows))
		for _, r := range rows {
			all = append(all, listed{r.e, v.status(r.e)})
		}
		return json.NewEncoder(out).Encode(all)
	}
	for _, r := range rows {
		if _, err := fmt.Fprintf(out, "%s  %s%s  %s\n", r.e.ID, strings.Repeat("  ", r.depth), r.e.Name, v.status(r.e)); err != nil {
			return err
		}
	}
	return nil
}
