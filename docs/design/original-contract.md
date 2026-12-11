# Session Map: portable identity before a pretty picker

**Historical design, not the current file format.** This contract describes the original goals for the picker and its optional Bay target. For the shipped JSON format, machine-local approvals and supported commands, use the [Session Map reference](../reference.md). Cross-host discovery, backup inventory and distributed scheduling below are design ideas, not features inferred from a map file.

## User journey

Today: launch the picker from any Herdr pane, group existing local work by topic, choose a saved omp/pi/Codex/Claude session, arbitrary command, or a shell. Later: change that entry's target to Bay; its name, identity, and selection UX stay the same. A repo folder becomes an optional shortcut for `bay`, not storage Bay must mount, nor a folder one must keep around. Selecting a session on a second laptop must disclose whether the session is live elsewhere, recoverable here, or only rebuildable. Multiple independent sessions may use the same remote and branch. Non-Git work is allowed.

## Portable map and machine bindings

Example data contract, not runnable configuration:

```yaml
sessions:
  db-rust:                              # stable ID; never infer it from the path
    group: Work/Databases
    title: DefraDB Rust
    source: {git: 'https://example.invalid/team/db.git', ref: main}
    open: {via: bay, recipe: './recipes/rust.yaml', entry: work}
    checkpoint: {target: private-backup, branch: 'sessions/db-rust'}
  notes:
    group: Personal/Notes
    title: Research shell
    open: {via: local, entry: shell}     # local cwd lives in the machine binding
```

The portable map contains titles, user-defined nesting/order, IDs, optional source/ref, recipe references, entry names, and logical backup aliases. Machine bindings record local checkout or runtime location, owner host, generation, and backup availability. Conversation IDs are private state keyed by entry and harness; keep them in the private portable backup, not in a public map. Actual secrets, host socket paths, provider tokens and absolute per-machine paths do not travel in the shared map. Pin or authenticate remotely sourced recipes; do not execute arbitrary host hooks on selection. Import existing folder layouts as a preview, never a recurring scan of the user's home or vault.

In the original [Bay implementation plan](https://github.com/shahzadlone/bay/blob/main/docs/design/bay-build-plan.md), an entry selects a named approved profile or policy; the machine binding resolves it to applied image/profile digests. Proposed states include `pinned`, `update available`, `queued until cold open` and `local conflict`. Browsing the map does not boot VMs, read dotfiles, publish a profile or refresh a live agent. Local unconfined entries need no Bay service.

## Select semantics

1. Live here → attach to its existing terminal. Two simultaneous opens cannot launch duplicate agents. Live elsewhere → explicit remote attach, move, or independent fork. Never silently start a competing writer.
2. Stopped with local state → start the existing guest; resume the chosen harness by its exact saved ID when supported. For omp an adapter can use `--resume <id>` after checking that state is present. `--continue` can select a different recent conversation; `--session-id` has create-if-missing semantics and is not evidence of recovery. Don't replay an interrupted turn with external effects automatically.
3. Backup only → show timestamp, source host, writable ownership, integrity status, exclusions, and last successful restore drill. Restore before launch. If expected state is missing or corrupt, say so; do not turn that failure into a fresh empty session.
4. Recipe only → offer a clearly labeled fresh clone using the requested ref or last verified checkpoint. No invented conversation or pending changes. For strict offline profiles use an available local mirror/bundle and prebuilt image, or report what is missing.

Define entries independently of storage: agent preset or custom adapter, exact guest argv such as `[echo, 'hello world']`, live shell or new shell at last recorded guest cwd, or no entry action. Choose global defaults, per-session overrides and one-shot overrides. CWD, exit handling, startup trigger and history policy are configurable. Switching agent does not delete state, change disks, or grant another credential. The UI exposes search, tree navigation, rename/reparent, attach, new/fork and confirmation for destructive actions; display local unconfined vs isolated explicitly. Backends may expose working/waiting only when they actually know; unknown is legitimate.

## Durable work ≠ Git publication

- Optional checkpoint broker: save approved source changes to a private WIP remote/ref, not automatically to `main`. Separate push authority from guest Git read. Prevent force-overwriting the last good checkpoint; avoid triggering privileged CI or deployment on checkpoint branches. Review options for local bare Git/bundles and private non-Git backups. Display last **successful** push and uncheckpointed work. No push via a host proxy while strict-off is selected.
- Recovery bundle: private clone including selected local/ignored state, notes, exact conversation and attachments, approved caches, app-consistent databases, recipe and manifest. Encrypt; hold independent retention and recovery keys outside agent reach. Guest can destroy its own files. On-disk or provider snapshots alone do not survive loss of their only host. GitHub is optional and a Git remote is not a backup of the terminal or VM.
- Transfer: quiesce, export, verify on destination, fence the old writer, then mark the new owner. Never copy a live backing store blindly. Offer a whole-library export with per-project manifests as well as individual moves. Memory snapshots are optional and compatibility-bound; cross-architecture recovery means data into compatible tools, not moving running CPUs.
- Workers: authorized host controller spawns disposable sibling guests from a scrubbed seed + selected inputs; fresh identity, narrower grants/limits, return patch/artifact. No manager socket, parent memory, bulk vault, or default write access to the parent repo. No cloud or nested virtualization required.

## Trust boundary during transition

A local legacy target preserves the old session, **not** the new isolation. A guest cannot see an unmounted host home merely because its git remote is the same. An unrestricted host agent outside that guest still has the file permissions and accessible service sockets of its own OS account. Keep host vault, maps, profiles, broker, VM management and backup administration away from agents; do not claim that owner-only file modes distinguish processes of the same owner. Stop/relaunch legacy sessions in guests or a deliberately restricted OS identity without admin groups, shared writable home or desktop/agent sockets. Separate data import from old executable hooks and credentials. A remote endpoint can still use whatever credential/operation it was authorized to receive.

## First end-to-end demonstration

Use a disposable fixture, not a personal vault. With the source laptop unavailable and no host checkout on the second machine, select a renamed/reparented map entry and recover a staged edit, an untracked note, an agent attachment and the intended conversation (place two conversations in the same repo). Select it twice without spawning a duplicate. Separately restore from **only** the recipe and Git checkpoint and confirm the picker labels what is missing. Try shell/echo with no model credentials. Proof is the observed behavior and restore manifest, not just an `export` exit code. See the original [Bay controls](https://github.com/shahzadlone/bay/blob/main/docs/design/bay-controls.md), [feasibility plan](https://github.com/shahzadlone/notes/blob/main/experiments/bay/feasibility-plan.md) and [measured Bay acceptance report](https://github.com/shahzadlone/bay/blob/main/docs/acceptance.md) for the distinction between proposed and completed checks.