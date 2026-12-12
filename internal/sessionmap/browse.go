package sessionmap

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shahzadlone/session-map/internal/nativeapp"
)

// Only an absent default map gets onboarding. An explicit recovery path, a
// corrupt document, a denied read or a missing runtime is never an empty tree.
func (x *invocation) welcome(verb nativeapp.Verb) error {
	s, out := x.store, x.out
	var err error
	if verb == nativeapp.List {
		if len(x.args) == 1 {
			_, err = fmt.Fprintln(out, "[]")
		} else {
			_, err = fmt.Fprintf(out, "No default map at %q. Restore your saved map or run `session-map init` to start an empty one.\n", s.path)
		}
		return err
	}
	v, err := newView(&tree{Version: 1, Entries: []entry{}}, nil)
	if err != nil {
		return err
	}
	v.initialize = func() error { return s.command("init", nil, io.Discard) }
	return s.interactive(v, out)
}

func (s store) interactive(v *view, out io.Writer) error {
	v.service = s
	v.previewPlan = s.plan
	v.focusTarget = func(id string) error { return s.presenterCommand([]string{"focus", id}, io.Discard) }
	id, err := pick(v, os.Stdin, os.Stdout)
	if err != nil || id == "" {
		return err
	}
	e := v.tree.Entries[v.tree.index(id)]
	if v.freshSelection() {
		return s.enroll(e, v.bindings[id].Recipe, out)
	}
	return s.openSelection(e, v.bindings)
}

func (x *invocation) browse(verb nativeapp.Verb) error {
	s, t, b, out := x.store, &x.tree, x.bindings, x.out
	v, err := newView(t, b)
	if err != nil {
		return err
	}
	if verb == nativeapp.TUI {
		return s.interactive(v, out)
	}
	v.service = s
	v.refresh()
	if err := v.model.ExpandAll(); err != nil {
		return err
	}
	type listed struct {
		entry
		Status string `json:"status"`
	}
	if len(x.args) == 1 {
		all := make([]listed, 0, v.model.Count())
		for i := range v.model.Count() {
			e, _, _ := v.row(i)
			status, err := v.model.StatusAt(i)
			if err != nil {
				return err
			}
			all = append(all, listed{e, status})
		}
		return json.NewEncoder(out).Encode(all)
	}
	for i := range v.model.Count() {
		e, depth, _ := v.row(i)
		status, err := v.model.StatusAt(i)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%s  %s%s  %s\n", e.ID, strings.Repeat("  ", depth), e.Name, status); err != nil {
			return err
		}
	}
	return nil
}
