# Session Map

![Session Map. Routes travel; launch approvals stay local.](docs/media/route-map.svg)

Pick the work you meant, not whichever chat was last active in a folder. Press **p** to see what opening an entry would do; press **Enter** to open it in your current terminal. Nothing starts just because you browse the map.

| Where the work lives | What you can do |
| --- | --- |
| **Bay microVM** | Open a verified existing project disk. A missing disk calls for recovery, not a fresh clone. |
| **Rootless Podman** | Review and attach to a locally approved container with persistent storage. It shares the host kernel. [Container guide](docs/reference-containers.md) |
| **Local · unconfined** | Pin an exact conversation in [OMP](docs/thread.md), [Pi](docs/harness-pi.md), [Codex](docs/harness-codex.md), or [Claude Code](docs/harness-claude.md), or bind a program. It still has your host user’s access. |
| **Already open in Herdr or Rex** | Press **f** to focus a [locally pinned pane or block](docs/reference-presenters.md). Focus never launches an agent. |

## Try a local tree

On Linux, build the picker with Go 1.24+ and a system C compiler (`cc`). The generated Vive code is included; building or using the picker does not download a Vive toolchain.

```sh
make build
export PATH="$PWD/bin:$PATH"
session-map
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

## One picker for many projects

For an existing Bay library, start with `session-map import-map --from-bay`. It proposes routes from the local registry without starting guests. Review the additions and rerun with `--apply --digest` and the printed digest. You can also [merge a portable map](docs/reference-import.md) from another machine. Use **m** in the picker to organize the result, or `session-map order ENTRY 1` to put a frequent project first.

**What survived?** Press **o** for the [recovery overview](docs/reference-recovery.md), or **c** on a Bay entry for [checkpoint publication](docs/reference-checkpoint.md) and [profile status](docs/reference-profile.md). A confirmed Git push, a verified disk backup, and a successful restore drill answer three different questions. None proves an unobserved guest has no newer work.

**Where should I resume?** Use a [pinned peer](docs/reference-peers.md) to attach to an existing remote writer without copying it. Use a [reviewed transfer](docs/reference-transfer.md) to move ownership or restore an independent fork. Opening a map never picks a new writer or falls back to the host shell.

## What travels with the map?

- **Portable:** the JSON file stores group names, entry IDs, and routes. A Bay route names a project ID; selecting it hands the terminal to `bay open --id PROJECT`. Install [Bay](https://github.com/shahzadlone/bay) separately for these routes. See the [example map](examples/maps/work.json).
- **Private to this machine:** a local route carries no path or command. `bind` records the working directory and exact arguments in private state, keyed by the absolute map filename and entry ID. Copying the map to a different filename does not copy that approval.

A journal export is data, not a workstation backup. Each adapter documents which native versions and records it can restore. The checkout and any external files need their own backup. For isolation from your home directory, run the harness **inside** the guest; a map entry pointing to a host harness does not isolate it.

**LOCAL UNCONFINED means no sandbox.** The authorized program runs with your host user’s access and environment. Protect the approved map path, and bind only a program and arguments you trust. The picker asks for confirmation; `session-map open ENTRY` uses the binding directly.

## Built with Vive

[Vive](https://github.com/vive-code-lang/vive) runs inside the binary. The [native sources](native/) implement command handling, tree validation, the picker, launch decisions, and the checks for Podman, Herdr, Rex and OMP. The host adapters perform Linux system calls, JSON/archive I/O and calls to those tools. Session Map does not shell out to a Vive interpreter and does not require a model subscription or hosted sandbox.

`make build` links the [Vive entry point](native/entry/) with the Linux host library. The `go install` distribution uses the same entry and routing code. Neither carries a separate Go picker or an alternate launch policy.

To change the native implementation, edit the `.vive` sources and run `make generate-vive`. `make check-vive` reproduces the checked-in C with the [pinned compiler](tools/vive-revision), and compares the routing decisions with the Vive Core reference interpreter. See the [generator](tools/vive-native.sh) for offline and trusted-source options.

## Reference

[Picker controls](docs/reference.md#picker-controls) · [Editing the tree](docs/reference.md#edit-without-changing-identity) · [Local authorization](docs/reference.md#authorize-local-execution-on-this-machine) · [Bay status and routing](docs/reference.md#bay-status-and-routing) · [Fresh enrollment](docs/reference.md#fresh-enrollment-from-a-portable-map)
