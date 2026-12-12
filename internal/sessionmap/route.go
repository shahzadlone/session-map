package sessionmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/shahzadlone/session-map/internal/nativebay"
)

func validBindingText(cwd string, argv []string) bool {
	if !utf8.ValidString(cwd) {
		return false
	}
	for _, s := range argv {
		if !utf8.ValidString(s) {
			return false
		}
	}
	return true
}
func bayPath() (string, error) {
	p := os.Getenv("SESSION_MAP_BAY")
	var err error
	if p == "" {
		p, err = exec.LookPath("bay")
		if err != nil {
			return "", err
		}
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("Bay executable must have a trusted, absolute path")
	}
	return p, nil
}
func (s store) launch(e entry, bindings map[string]binding) error {
	_, err := s.route(e, bindings[e.ID], true)
	return err
}

// The workflow holds the lease until exec replaces this process, or releases
// it if any later effect fails. No Go branch chooses which command to launch.
func (s store) route(e entry, b binding, opening bool) (nativebay.Description, error) {
	var lease *os.File
	var profile string
	defer func() {
		if lease != nil {
			lease.Close()
		}
	}()
	return nativebay.Route(opening, e.Kind, b.local(), b.Container != nil, b.ThreadID != "" || b.Harness != "", e.Digest != "",
		func(op nativebay.Operation, arg uint64) (uint64, error) {
			switch op {
			case nativebay.Registry:
				phases, selectedProfile, err := bayPhases(e.Bay)
				profile = selectedProfile
				if err != nil {
					return 0, nil // unknown, not absent
				}
				if _, ok := phases[e.Bay]; ok {
					return 2, nil
				}
				return 1, nil
			case nativebay.ProbeProject:
				if !bayPlanReady(e.Bay, profile) {
					return nativebay.InvalidProject, nil
				}
				var obs struct {
					Version                       int
					ID, Decision, Reason, Runtime string
				}
				if err := bayJSON(&obs, "plan", "--json", e.Bay); err != nil {
					return nativebay.InvalidProject, nil
				}
				return nativebay.Project(obs.Version, e.Bay, obs.ID, obs.Runtime, obs.Decision, obs.Reason), nil
			case nativebay.RecoveryCompatible:
				veto, err := s.recoveryVeto(e)
				if veto || err != nil {
					return 0, err
				}
				return 1, nil
			case nativebay.PriorState:
				prior, err := s.recoveryKnown(e)
				if err != nil {
					return 0, err
				}
				if prior {
					return 2, nil
				}
				return 1, nil
			case nativebay.RecipeMatches:
				if b.Recipe.matches(e) {
					return 1, nil
				}
				return 0, nil
			case nativebay.CheckThread:
				if b.Harness != "" {
					return 1, verifyHarness(b, opening)
				}
				return 1, checkThreadBinding(b)
			case nativebay.LeaseThread:
				var err error
				id := b.ThreadID
				if b.Harness != "" {
					id = harnessLeaseKey(b.Harness, b.HarnessID)
				}
				lease, err = s.threadLease(id)
				return 1, err
			case nativebay.EnterDirectory:
				return 1, os.Chdir(b.Dir)
			case nativebay.ExecLocal:
				fmt.Fprintf(os.Stderr, "LOCAL UNCONFINED: %q in %q\n", b.Argv[0], b.Dir)
				env := os.Environ()
				for i, s := range env {
					if strings.HasPrefix(s, "PWD=") {
						env[i] = "PWD=" + b.Dir
						break
					}
				}
				return 1, syscall.Exec(b.Argv[0], b.Argv, env)
			case nativebay.ExecBay:
				p, err := bayPath()
				if err != nil {
					return 0, err
				}
				return 1, syscall.Exec(p, []string{p, "open", "--id", e.Bay}, os.Environ())
			case nativebay.Deny:
				switch arg {
				case 0:
					return 0, errors.New("groups cannot be launched")
				case 1:
					return 0, fmt.Errorf("no machine-local binding for %q", e.Name)
				case 3:
					return 0, errors.New("inspect the container and use container open --reviewed, or review in the picker")
				}
			}
			return 0, errors.New("invalid native route effect")
		})
}

type cappedOutput struct{ buf bytes.Buffer }

func (w *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > maxBytes-w.buf.Len() {
		return 0, errors.New("Bay status output too large")
	}
	return w.buf.Write(p)
}
func bayJSON(dst any, args ...string) error {
	p, err := bayPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.WaitDelay = 200 * time.Millisecond
	var buf cappedOutput
	cmd.Stdout = &buf
	if err = cmd.Run(); err != nil {
		return err
	}
	return json.Unmarshal(buf.buf.Bytes(), dst)
}

// Select at most one profile tag while reading the inventory. Opening needs
// it to know whether Bay would initialize the profile store during its plan.
func bayPhases(selected string) (map[string]string, string, error) {
	if !bayRegistryReady("") {
		return nil, "", errors.New("no initialized local Bay registry; no inventory was read")
	}
	var list []struct {
		ID      string `json:"id"`
		Phase   string `json:"phase"`
		Profile string `json:"profile"`
	}
	if err := bayJSON(&list, "list", "--json"); err != nil {
		return nil, "", err
	}
	if list == nil {
		return nil, "", errors.New("invalid Bay list response")
	}
	var profile string
	phases := make(map[string]string, len(list))
	for _, row := range list {
		_, duplicate := phases[row.ID]
		if err := nativebay.PhaseRow(row.ID, len(row.Phase), cleanName(row.Phase), duplicate); err != nil {
			return nil, "", err
		}
		if row.ID == selected {
			profile = row.Profile
		}
		phases[row.ID] = row.Phase
	}
	return phases, profile, nil
}
