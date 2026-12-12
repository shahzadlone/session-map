# Session Map

![Session Map. Routes travel; launch approvals stay local.](docs/media/route-map.svg)

Pick the work you meant, not whichever chat was last active in a folder. Press **p** to see what opening an entry would do; press **Enter** to open it in your current terminal. Nothing starts just because you browse the map.

| Where the work lives | What you can do |
| --- | --- |
| **Bay microVM** | Open a verified existing project disk. A missing disk calls for recovery, not a fresh clone. |
| **Rootless Podman** | Review and attach to a locally approved container with persistent storage. It shares the host kernel. [Container guide](docs/reference-containers.md) |
| **Local · unconfined** | Bind an exact program or [an OMP conversation](docs/thread.md). This gives the program your host user’s access. |
| **Already open in Herdr or Rex** | Press **f** to focus a [locally pinned pane or block](docs/reference-presenters.md). Focus never launches an agent. |

## Try a local tree

On Linux with Go 1.24 or newer, install the picker and put it on your `PATH`:

```sh
GOBIN="$HOME/.local/bin" go install github.com/shahzadlone/session-map/cmd/session-map@latest
export PATH="$HOME/.local/bin:$PATH"
```

Start in any directory. If you do not yet have a default map, `session-map list` tells you how to start, and `session-map` opens a welcome screen. Press **i** to create an empty map or **q** to leave without writing anything. If you already have a saved map, restore it instead. Nothing scans your folders or starts a program.

From the shell, this creates a **Work → Show directory** entry that runs `/bin/pwd` there. No Bay installation, VM, or multiplexer needed:

```sh
session-map init                     # skip if you already pressed i in the picker
work=$(session-map add group Work)
here=$(session-map add --parent "$work" local 'Show directory')
session-map bind "$here" "$PWD" -- /bin/pwd
session-map plan "$here" --json       # no launch
session-map
```

Press **→** to expand Work, then **↓** and **Enter** to inspect the working directory and command. **Enter** again runs `pwd` and returns you to your shell; **Esc** cancels at the review screen. The default map is `~/.config/session-map/map.json` unless you set `XDG_CONFIG_HOME`. To use a different file, put `--map FILE` before the command.

## Find a destination

![The picker expands Work, filters for Show directory, reviews the local launch, and runs pwd in /tmp.](docs/media/picker.gif)

A real terminal recording with a disposable map. Filter across collapsed groups, inspect the selected route, then review its exact local command before launch. Preview never runs the command. Set `NO_COLOR=1` for the same information without colored highlights.

## What travels with the map?

- **Portable:** the JSON file stores group names, entry IDs, and routes. A Bay route names a project ID; selecting it hands the terminal to `bay open --id PROJECT`. Install [Bay](https://github.com/shahzadlone/bay) separately for these routes. See the [example map](examples/maps/work.json).
- **Private to this machine:** a local route carries no path or command. `bind` records the working directory and exact arguments in private state, keyed by the absolute map filename and entry ID. Copying the map to a different filename does not copy that approval.

**LOCAL UNCONFINED means no sandbox.** The authorized program runs with your host user’s access and environment. Protect the approved map path, and bind only a program and arguments you trust. The picker asks for confirmation; `session-map open ENTRY` uses the binding directly.

## Built with Vive

The [routing policy](internal/viveplan/planner.vive) is written in [Vive](https://github.com/vive-code-lang/vive). Regeneration evaluates every policy input with both native Vive and the Core reference interpreter. The ordinary build uses the checked-in results; it needs no Vive compiler. The Linux terminal, filesystem and external-tool adapters are Go. No model subscription or hosted sandbox is required.

To verify the checked-in policy tables on a development machine, run `sh internal/viveplan/generate.sh --check`. See the [generation script](internal/viveplan/generate.sh) for the compiler pin and offline/source options.

## Reference

[Picker controls](docs/reference.md#picker-controls) · [Editing the tree](docs/reference.md#edit-without-changing-identity) · [Local authorization](docs/reference.md#authorize-local-execution-on-this-machine) · [Bay status and routing](docs/reference.md#bay-status-and-routing) · [Fresh enrollment](docs/reference.md#fresh-enrollment-from-a-portable-map)
