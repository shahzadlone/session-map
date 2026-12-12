package sessionmap

import (
	"errors"
	"io"
	"slices"

	"github.com/shahzadlone/session-map/internal/nativeapp"
)

const usage = `session-map [--map FILE] [COMMAND]
  (no command)                       open the terminal tree in this pane
  init                               create an empty map
  list [--json]                      list entries and current status
  plan ENTRY [--json]                 preview route and boundary; never opens
  add [--parent GROUP] group NAME | local NAME | container NAME | bay NAME BAY_ID
  rename ENTRY NAME                  change the display name
  reparent ENTRY [GROUP]             move to a group, or to the root
  order ENTRY RANK|auto              rank a sibling (1..65535) or use name order
  retarget ENTRY local | container | bay BAY_ID    change target without changing entry ID
  remove ENTRY                       remove a leaf or empty group
  recipe (--repo HTTPS_URL --digest SHA256 | --clear) ENTRY
  bind-recipe ENTRY /ABS/REVIEWED_RECIPE     approve local bytes for fresh enrollment
  enroll --fresh ENTRY                       create new project; never recover or open
  fork-map --prefix PREFIX INVENTORY.json    print a Bay-only tree for restored backup forks
  import-map [--json] [--apply --digest SHA256] FILE   review or merge a portable library
  import-map --from-bay [--parent GROUP] ...        propose routes from the local registry
  recovery status|verify|attest-drill ...    see project ownership and recovery evidence
  checkpoint ENTRY [--json]            show checkpoint and confirmed publication evidence
  profile ENTRY [--json]               inspect selected/applied guest profile and network
  peer bind|inspect|refresh|status|attach|unbind ...   manage a private verified peer
  transfer ...                        review or perform a Bay move or recovery
  harness pi|codex|claude ...          inspect, bind or transfer an exact local journal
  bind ENTRY DIR -- /ABS/PROGRAM [ARG ...]  authorize a local launch
  unbind ENTRY | bindings            revoke or inspect local authorizations
  import-folders [--parent GROUP] [--apply] DIR   preview or add unbound entries
  thread ...                         bind or transfer an exact local OMP conversation
  presenter pin|inspect|focus|unpin ...     link a live pane on this machine
  container bind|inspect|open ...     review and enter a rootless Podman container
  open ENTRY                         open the target in the current terminal`

func Run(args []string) error { return runEntry(args) }

func (s store) command(cmd string, args []string, out io.Writer) error {
	return s.dispatch(cmd, args, out, false)
}

// Never launch a newly substituted target or a revoked/changed binding from a stale picker.
func (s store) openSelection(selected entry, previous map[string]binding) error {
	t, err := s.load()
	if err != nil {
		return err
	}
	i := t.index(selected.ID)
	var current entry
	if i >= 0 {
		current = t.Entries[i]
	}
	decide := func(reloaded, exists bool, old, now binding) nativeapp.Selection {
		return nativeapp.SelectionAction(selected.Kind, current.Kind, selected.Bay, current.Bay, reloaded, exists,
			old.Container != nil && now.Container != nil && *old.Container == *now.Container,
			old.ThreadID == now.ThreadID && sameHarness(old, now), old.Dir == now.Dir, slices.Equal(old.Argv, now.Argv))
	}
	action := decide(false, false, binding{}, binding{})
	var approved binding
	if action == nativeapp.LoadApproval {
		b, err := s.bindings()
		if err != nil {
			return err
		}
		var exists bool
		approved, exists = b[selected.ID]
		action = decide(true, exists, previous[selected.ID], approved)
	}
	switch action {
	case nativeapp.OpenContainer:
		return launchContainer(selected, approved.Container)
	case nativeapp.OpenRoute:
		return s.launch(selected, previous)
	case nativeapp.StaleLocal:
		return errors.New("launch authorization changed; reopen the picker")
	case nativeapp.StaleContainer:
		return errors.New("container approval changed; reopen the picker")
	default:
		return errors.New("target changed; reopen the picker")
	}
}
