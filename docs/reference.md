# Session Map reference

[Back to Session Map](../README.md)

For why portable routes and machine-local approvals are separate, see the [original design contract](design/original-contract.md). This reference describes what ships today.

Run `session-map` in an existing Herdr pane or a normal Linux terminal. The picker uses that terminal; it does not create another pane, start a multiplexer, or need access to a Herdr socket. Selecting a Bay project replaces the picker with `bay open --id PROJECT`. Selecting **LOCAL UNCONFINED** runs a machine-authorized program as your host user. A local-only map works without a Bay executable, service, or VM.

## Install

Linux, Go 1.24+ with cgo enabled, and a C compiler. There are no third-party Go dependencies. The checked-in compiler output is built locally; normal builds and session launches do not need the Vive SDK.

```sh
go install github.com/shahzadlone/session-map/cmd/session-map@latest
```

Put the Go install directory on your `PATH`, or run `make build` in this repository and use `bin/session-map`. Install [Bay](https://github.com/shahzadlone/bay) separately on `PATH` only if you use Bay targets. If migrating from the former bundled picker, use the new executable at the **same map path**: both the portable file format and the machine-local binding location are unchanged.

## Create a tree

On first use, `session-map list` explains how to create or restore the missing default map; `list --json` returns `[]`. Neither writes files. The picker offers **i** to initialize or **q** to quit. Initialization never overwrites a map, including one installed while the welcome screen is open. An explicit `--map FILE` that is missing, unreadable, or invalid remains an error. An invalid existing default map is not treated as first use.

The default map is `$XDG_CONFIG_HOME/session-map/map.json` (normally `~/.config/session-map/map.json`). There is no automatic lookup in a checkout. Put `--map FILE` **before** the command to use a different portable map, including when launching the TUI.

```sh
session-map init
work=$(session-map add group Work)
services=$(session-map add --parent "$work" group Services)
api=$(session-map add --parent "$services" bay 'Payments API' payments)
notes=$(session-map add --parent "$work" local 'Research notes')
session-map bind "$notes" "$HOME/notes" -- /bin/bash --noprofile --norc
session-map
```

`payments` must be an enrolled Bay project to open. `$HOME/notes` must be an existing directory; no folder is required for a Bay entry. `add` writes a newly generated 32-hex **map entry ID** to stdout. This is independent of the **Bay project ID**, the display name, and any folder or conversation ID. Group names, including `/`, are literal labels. Siblings are sorted by name unless ranked explicitly. Labels are not filesystem paths.

## Picker controls

| Key | Action |
| --- | --- |
| Up/Down or `k`/`j` | Move through visible rows; scroll at the viewport edge. |
| Right or `l` | Expand a group; if already expanded, enter its first visible child. |
| Left or `h` | Collapse the selected group, or move to the parent. |
| `/` | Filter names and Bay IDs (case-insensitive); matching ancestors are visible even in collapsed groups. Matching a group includes its descendants. |
| Enter | Apply a filter while editing; otherwise toggle a group or open a leaf. A bound local target shows cwd and argv and requires a second Enter. |
| `n`, then `y` | Review and confirm **fresh enrollment**, only for a recipe-only project with matching local approval. Enter cannot confirm enrollment. Esc cancels. |
| Esc | Cancel a local launch, or clear the filter. Clearing restores normal expansion. |
| `p` | Read-only route preview: boundary, proposed action, reason, source and observation time. Esc, Enter or `p` returns to the tree **without launching**. |
| `f` | Focus an explicitly pinned Herdr pane or Rex block. Failure leaves the picker open; there is no launch fallback. |
| `m` | [Manage the library](reference-picker-library.md): edit entries or review an import without leaving the picker. |
| `o`, `c` | Open the library recovery overview, or inspect selected Bay entry evidence. Neither contacts a peer or starts a project. |
| `r`, `q`, Ctrl-C | Refresh Bay status, quit, or cancel the picker. |

The tree uses an alternate screen. On selection it restores the terminal, leaves the alternate screen, then executes the target in the same pane; exiting the target returns to the calling shell. `session-map open ENTRY` skips the picker/second confirmation and uses the same routing and machine authorization. Herdr detach and Bay guest persistence are different operations: [Herdr's session state reference](https://herdr.dev/tui/docs/session-state/) describes what survives a detach or server restart. Session Map does not capture or replay terminal history.

## Preview before you open

`session-map plan ENTRY` prints a human-readable result; `session-map plan ENTRY --json` prints a versioned observation (`id`, `name`, `boundary`, `action`, `reason`, `source`, `observed_at`). A valid refusal is a successful observation, not a CLI error. Scripts must read `action`. No transcript body, argv, token, or filesystem path belongs in the report; choose a non-secret display name. A preview is not a lease or reusable permission.

For Bay, a registered ID is checked with `bay plan --json PROJECT`. The Vive policy reconciles the native runtime with Bay's ownership/open decision. `attach` means a running guest, not proof of an active conversation. `resume` means a cold open of an existing disk, not proof that an interrupted turn will replay. `restore-required` never starts a guest. `fresh-enrollment-available` is only an offer; the separate `enroll --fresh` flow still requires exact machine approval. Unknown or contradictory evidence yields `refuse`.

A host binding reports `local-launch` and stays explicitly unconfined. A bound Podman entry reports `inspect-required`: run `container inspect ENTRY` for a fresh review of its container and storage, not a cached runtime guess. There is no cross-host inventory scan. Opening an existing terminal via `f` and opening a project via Enter are distinct operations.

## Edit without changing identity

```sh
session-map list                      # ID, indented name, kind/status
session-map list --json               # JSON array including parent IDs and status
session-map rename "$api" 'Ledger API'
session-map order "$api" 1            # ranked siblings first; use auto for normal name order
session-map reparent "$api" "$work"    # omit the group to move to root
session-map retarget "$notes" bay notes  # after enrolling notes in Bay; drops old local approval
session-map retarget "$notes" local   # returns as an unbound local entry
session-map remove "$notes"           # rejects non-empty groups
```

Renaming/reparenting preserves the entry ID and its binding. `retarget` changes only routing: it neither migrates files/conversations nor enrolls or deletes a VM. Removing a local entry drops its binding, not its files. The CLI rejects duplicate IDs, duplicate Bay project targets, missing/non-group parents and cycles. A map is capped at 4 MiB, 10,000 entries, and 64 nested groups. CLI writes serialize and atomically replace the file. `init` will not overwrite anything.

For a shareable starting point, copy [work.json](../examples/maps/work.json). The v1 top-level fields are `version: 1` and `entries` (array). Each entry has `id`, `name`, `kind` (`group`, `bay`, `local`, `container`), optional `parent` (a group ID), and `bay_id` for Bay targets. Optional `order` ranks siblings: 1–65535 sort first, lower numbers first; ties and unranked siblings use name order. Absent or zero means unranked. Older clients reject the optional field or unfamiliar kinds rather than misinterpreting them. Bay leaves may also carry a `repo` HTTPS URL and `recipe_sha256` pin together. **No host path, argv, checkout, recipe body, container/volume ID, pane ID, or hook belongs in the portable map.** Unknown fields are rejected.

## Authorize local execution on this machine

```sh
session-map bind ENTRY '/absolute/or/relative/cwd' -- /absolute/program 'one argument' another
session-map bindings                 # JSON keyed by entry ID: local argv/cwd or recipe approval
session-map unbind ENTRY
```

`bind` accepts an executable by absolute path and exact argument boundaries, not a shell command string. It may replace a previous binding. Spaces, wildcards, and shell metacharacters inside arguments are passed literally; quote them in your invoking shell. No interpreter is added. Bind only a trusted executable and review its arguments, working directory and startup behavior. Explicitly authorizing an interpreter, repo hook, plugin-enabled editor, or agent still gives it **all of your user authority**. Avoid putting credentials in argv. No file permission protects you from other unrestricted processes already running as your UID.

Bindings are private to the operator under `$XDG_STATE_HOME/session-map` (normally `~/.local/state/session-map`), scoped to the **absolute map filename + entry ID**. A copied or moved map at a different filename cannot replay those approvals. Protect the state directory **and its ancestors**; its directory and binding files must be owned by you with no group/other access. Keep the authorized map path under operator control; another file substituted at that exact path can reuse IDs to refer to *previously authorized* commands. A changed/revoked target discovered while the picker is open is not silently launched. The local program gets the normal host environment. A portable file is not an authorization or a backup of these bindings.

For a specific conversation, use the native selection and transfer instructions for [OMP](thread.md), [Pi](harness-pi.md), [Codex](harness-codex.md), or [Claude Code](harness-claude.md). An exact local binding remains unconfined. Transferring a journal does not install a harness, copy login tokens, or grant permission to open anything.

## Manage an existing library

- [Review a portable map or import the local Bay registry](reference-import.md). Neither preview nor application enrolls projects, fetches recipes or grants bindings.
- [Recovery evidence](reference-recovery.md), [checkpoint publication](reference-checkpoint.md), and [guest profile/network status](reference-profile.md) describe different evidence and its limits. A local checkpoint is not a confirmed push; a recipe is not a backup.
- [Peer attach](reference-peers.md) uses an explicitly pinned SSH destination. There is no automatic peer discovery or implicit remote handoff.
- [Cold transfer](reference-transfer.md) separates backup, move and independent-fork review from application. Protect the encryption key separately; a verified archive is not a restore drill.

## Preview folder labels

```sh
session-map import-folders --parent "$work" "$HOME/projects"
session-map import-folders --parent "$work" --apply "$HOME/projects"
```

Preview returns a JSON array of proposed names without editing the map. Apply adds **unbound** local leaves and prints their IDs. Both read only the named directory's immediate children. Hidden entries, non-directories, symlinks, and sibling labels already present are skipped. There is no ongoing scan, implicit `bind`, recursive home search, Git operation, or script execution.

## Open a restored library without retargeting every entry

A Bay **move** preserves its project ID; use the existing portable map on the new host. A backup **fork** deliberately creates new IDs. After a whole-library import, generate a separate tree for those forks rather than editing 50 routes individually:

```sh
# On the destination, use the same prefix in both commands.
umask 077
maps=$(mktemp -d)
bay verify --key "$KEY" "$LIBRARY" > "$maps/inventory.json" &&
bay import --key "$KEY" --fork-prefix recovered- "$LIBRARY" &&
session-map --map "$ORIGINAL_MAP" fork-map --prefix recovered- "$maps/inventory.json" > "$maps/recovered.json" &&
session-map --map "$maps/recovered.json"
```

`fork-map` prints portable JSON only. It reads the original map and inventory, not a vault, binding store, VM disk or runtime socket. It preserves the names, entry IDs and nesting of matching Bay leaves; unmapped backup members, unrelated leaves, **all local commands**, fresh-enrollment recipes and machine authorizations are omitted. Never redirect its output over the original map. The inventory alone is not evidence that a disk was imported: wait for `bay import` to succeed. Neither generating nor browsing the tree boots a guest.

## Fresh enrollment from a portable map

**Restore a backup if you need prior work.** A recipe rebuilds a new project from Git and approved guest settings. It does not restore dirty files, attachments, or conversations. Transfer the map and obtain the reviewed Bay recipe separately; do not include credentials in the public URL or map.

```sh
# Map author: review a Bay v1 JSON recipe with a pinned image. For a reproducible
# Git revision, also pin its "commit"; otherwise enrollment uses current remote HEAD.
recipe=/absolute/path/to/reviewed.json
# For an existing public-source project, `bay recipe payments` emits its v1
# recipe (including the enrolled revision and image); review before distributing.
digest=$(sha256sum -- "$recipe" | cut -c1-64)
session-map recipe --repo https://github.com/OWNER/REPO.git --digest "$digest" "$api"

# Destination: install/register the exact image and any required profile in Bay,
# review the recipe bytes, URL and Bay ID, then authorize a local file explicitly.
session-map list --json
session-map bind-recipe "$api" /absolute/path/on/this/machine/reviewed.json
session-map enroll --fresh "$api"
# Only after successful enrollment:
session-map open "$api"
```

`recipe` stores **only** the public HTTPS URL and lowercase SHA-256 on the selected Bay leaf. `bind-recipe` accepts an absolute regular file (not a final symlink, at most 64 KiB); it checks the pin and records approval for **this map path, entry ID, Bay ID, URL and digest**. No browsing or enrollment downloads a recipe or searches for a host checkout. The URL must use a DNS hostname and contain no userinfo, query, or fragment. Only authorize a repository you know to be public and trustworthy: syntax cannot prove public accessibility or DNS routing.

`enroll --fresh` requires a successful registry list with that Bay ID absent and no matching prior disk, ownership or peer evidence. Unreadable recovery history is not permission to start over. It checks local approval and recipe bytes again, and passes the verified snapshot as a private anonymous regular file: `bay enroll --recipe /proc/self/fd/3 --repo URL BAY_ID`. Bay's enrollment accepts a new ID only; a concurrent or existing registration cannot be overwritten. Registry errors, missing runtime disks, digest mismatch, unavailable images and failed opens **do not trigger enrollment**. Use `session-map unbind ENTRY` to revoke local approval or `session-map recipe --clear ENTRY` to remove the metadata and approval. Retargeting to a different Bay ID or kind also clears both.

## Bay status and routing

Listing, TUI startup and manual refresh call `bay list --json` only if the map includes Bay routes. One `bay doctor` inventory checks for missing registered disks. An absent ID with recipe metadata is `recipe-only (fresh)` only when the map has no known conflicting private history. `review recovery evidence` is not a fresh offer. Other absent IDs without a recipe are `not enrolled`. Without an inventory the displayed phase is **only the registry's report**. Enter / `open` now requires the project's current `bay plan --json PROJECT` result to allow a cold open or attachment **before** handing off to `bay open --id PROJECT`. An unavailable or older Bay that cannot provide that evidence is refused. No failure falls back to local execution or a fresh clone. Set `SESSION_MAP_BAY=/absolute/path/to/bay` to override the executable resolved on your trusted host `PATH`.

Run `make build check test`. The Linux PTY tests use disposable maps. The Bay contract tests cover list/plan/open without creating a VM. `make check-vive` recomputes the shipped C sources with the pinned Vive toolchain and checks the routing decisions against Core Reference. For the optional same-host drill, build the picker and run:

```sh
python3 tests/terminal-handoff.py ./bin/session-map "$(command -v omp)" "$(command -v herdr)" "$(command -v rex)"
```

The drill creates private Unix sockets, disposable homes and two competing synthetic conversations. It opens the older conversation in a real Herdr pane, checks that a second open is refused, moves a dirty checkout, imports the selected transcript and attachment into a new OMP store, then opens the same conversation in Rex. No model turn, personal session, or remote GUI is required. This is not a second-laptop or VM-capacity benchmark.

See the [presenter](reference-presenters.md), [container](reference-containers.md), and [OMP transfer](thread.md) guides for their individual checks. Terminal implementation references: [termios(3)](https://man7.org/linux/man-pages/man3/termios.3.html) and [xterm control sequences](https://invisible-island.net/xterm/ctlseqs/ctlseqs.html).
