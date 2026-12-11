# Session Map

![A route diagram branches from Work to a Bay project or a local host program.](docs/media/route-map.svg)

Pick a project by name and open it in the terminal you’re already using. A **Bay** entry opens an enrolled project by ID. A **local** entry runs a program you’ve authorized on this machine. Use either kind on its own, or organize both in one tree.

## Try a local tree

On Linux with Go 1.24 or newer, install the picker and put it on your `PATH`:

```sh
GOBIN="$HOME/.local/bin" go install github.com/shahzadlone/session-map/cmd/session-map@latest
export PATH="$HOME/.local/bin:$PATH"
```

Start in any directory. This creates a **Work → Show directory** entry that runs `/bin/pwd` there. No Bay installation, VM, or multiplexer needed.

```sh
session-map init
work=$(session-map add group Work)
here=$(session-map add --parent "$work" local 'Show directory')
session-map bind "$here" "$PWD" -- /bin/pwd
session-map
```

Press **→** to expand Work, then **↓** and **Enter** to inspect the working directory and command. **Enter** again runs `pwd` and returns you to your shell; **Esc** cancels at the review screen. The default map is `~/.config/session-map/map.json` unless you set `XDG_CONFIG_HOME`. To use a different file, put `--map FILE` before the command.

## Find a destination

![The picker expands Work, filters for Show directory, reviews the local launch, and runs pwd in /tmp.](docs/media/picker.gif)

Real picker recording with a disposable map. Type `/show` to find the entry even when its group is collapsed. Press **Enter** to apply the filter, **↓** to select the entry, then **Enter** to review. The final `/tmp` is output from `pwd`, not from the picker.

## What travels with the map?

- **Portable:** the JSON file stores group names, entry IDs, and routes. A Bay route names a project ID; selecting it hands the terminal to `bay open --id PROJECT`. Install [Bay](https://github.com/shahzadlone/bay) separately for these routes. See the [example map](examples/maps/work.json).
- **Private to this machine:** a local route carries no path or command. `bind` records the working directory and exact arguments in private state, keyed by the absolute map filename and entry ID. Copying the map to a different filename does not copy that approval.

**LOCAL UNCONFINED means no sandbox.** The authorized program runs with your host user’s access and environment. Protect the approved map path, and bind only a program and arguments you trust. The picker asks for confirmation; `session-map open ENTRY` uses the binding directly.

## Reference

[Picker controls](docs/reference.md#picker-controls) · [Editing the tree](docs/reference.md#edit-without-changing-identity) · [Local authorization](docs/reference.md#authorize-local-execution-on-this-machine) · [Bay status and routing](docs/reference.md#bay-status-and-routing) · [Fresh enrollment](docs/reference.md#fresh-enrollment-from-a-portable-map)
