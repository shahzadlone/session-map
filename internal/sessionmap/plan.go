package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/shahzadlone/session-map/internal/nativebay"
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
	e := t.Entries[i]
	p, err := s.route(e, b[id], false)
	if err != nil {
		return routePlan{}, err
	}
	return routePlan{Version: 1, ID: e.ID, Name: e.Name, Boundary: p.Boundary, Action: p.Action,
		Reason: p.Reason, Source: p.Source, ObservedAt: time.Now().UTC()}, nil
}

func (s store) planCommand(args []string, out io.Writer) error {
	id, asJSON, err := nativebay.Request(args)
	if err != nil {
		return err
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
