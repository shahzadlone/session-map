# Recovery evidence

Use `session-map recovery status` for all Bay routes in the current map, or `session-map recovery status ENTRY` for one. Add `--json` for structured output. Local, container and heading rows have no Bay recovery status. This is an inventory, **not** an open, transfer, ownership lease, scheduler or scan for backups. The suggested action describes the next review, not an instruction already executed.

## Record an authenticated backup or handoff

```sh
session-map recovery verify --key /secure/key ENTRY /media/backup/project.bay
session-map recovery verify --all --key /secure/key --source-label laptop-a /media/backup/library.bay
session-map recovery history ENTRY
```

`verify` invokes the trusted local Bay CLI's `bay verify --key KEY ARCHIVE` and accepts only its successful, bounded inventory. It checks the archive kind, project IDs, and, for a one-project move, the destination owner. With `--all`, one verification records receipts for the intersection of the authenticated project IDs and this map's Bay entries. Without it **only the named entry** gets a receipt. If no selected target matches, verification fails. The target is checked again before recording. A move is not an independent-fork backup. Successful verification does not import or boot anything.

The displayed SHA-256 is of the exact **encrypted bytes** Bay verified. Filename, mtime and an inventory JSON supplied by another process are not identities. The command pins a selected regular file (no final symlink), takes a private ciphertext snapshot, and hashes that snapshot. It uses a filesystem reflink if possible; otherwise allow staging space for the archive under the private state directory. Staging is removed on ordinary return; a killed verifier can leave an owner-private `.verify-*` directory with ciphertext. Remove such remnants only after determining there is no verification in progress. No plaintext guest disk or key is staged. Bay itself requires an operator-owned private regular key file containing exactly 32 bytes. The key must be explicitly selected **every time**. Session Map neither reads it itself nor retains its bytes, filename, archive filename, or Bay diagnostics. Keep keys and backups on separately secured storage.

**The verification time is not a backup time.** Bay's current `verify` output does not expose creation time, source host/owner, or project generation. An optional `--backup-at 2026-01-02T03:04:05Z` is the operator's stated backup creation time, never an authenticated timestamp. An optional `--source-label LABEL` is an operator label, not a machine identity; it accepts up to 80 ASCII letters, digits, spaces, dots, dashes and underscores. Without a declared backup time, backup age is unknown. Receipts use local UTC wall-clock time, not a trusted external clock. “Last verified” means most recently recorded verification, **not** newest contents. Verification of an old archive today must not make its backup age look newer.

## Record a restore drill or an ownership observation

```sh
session-map recovery attest-drill --sha256 EXACT_VERIFIED_BACKUP_SHA256 ENTRY
session-map recovery record-owner ENTRY
```

Use `attest-drill` only **after you have independently restored and checked the named project** from these exact encrypted bytes. The SHA-256 must identify a full backup verified for that entry and Bay project. This records when the operator made the assertion; Session Map did **not** perform or witness the drill. Integrity verification alone never creates this record. A drill of one project is not a drill of every project in its library archive. After verifying a different backup, status keeps the previous drill and explicitly marks that it does not match the last verified backup. It never claims a distinct physical host, source-offline test, successful boot, intact conversation, attachment or checkout based on a receipt. See [Bay's independent recovery drill](https://github.com/shahzadlone/bay/blob/main/docs/reference/transfer.md#rehearse-losing-the-source-laptop) for suitable checks.

`record-owner` retains an explicit, historical observation of the local registry owner, generation, phase and (where reported) retirement destination. Ordinary `status` does not write this observation. A Bay owner ID identifies a registry, not hardware. A retired source with a destination is evidence of a handoff, **not** proof it was imported or is live elsewhere. An archive destination alone never proves current ownership.

## Interpreting the report

Status reads `bay list --json` once, then `bay plan --json PROJECT` for each selected registered project. It requires an existing local Bay registry and, for a project plan, its lock, profile and runtime directories and runtime links; missing prerequisites are unknown rather than a request to initialize them. Local-running and local-stopped require a recognized plan with matching project, phase, owner and generation; runtime and Bay's authorized decision must agree. Retirement, interrupted retirement, other blocks, missing disks and unknown results are distinct. Unknown or contradictory evidence is not permission to start anything. A recipe alone on an absent, otherwise unobserved project offers a **fresh** checkout, never restoration of saved work. Historical backups of an absent or missing local disk can suggest reviewing an independent fork; transfers still require a separately selected archive/key and a fresh review. A saved backup receipt says nothing about whether its media or key still exist.

An explicit peer pin or observation belongs to the exact Bay route, and is not refreshed over the network by status. A previously observed peer is labeled historical; use `peer inspect ENTRY` to check it. Conflicting owner/generation, move destination or peer evidence requires investigation on the responsible registries. A Git checkpoint/push is not a full backup and is not counted. No archive is inferred from environment paths, map labels, recipe sources, Git state or unregistered folders.

The ledger is a private, owner-only document under `$XDG_STATE_HOME/session-map` (default `~/.local/state/session-map`), keyed by absolute map path. Each association additionally matches the stable map entry ID **and** current Bay project ID. Changing the target does not transfer its history to the new project. Copying the portable map does not copy receipts, keys or permissions. History keeps older verifications, operator attestations and owner observations; it is not tamper-evident against the operating user, and is not a replacement for an independently retained backup. The same bounded private-document size limit as other Session Map metadata applies; a full ledger refuses a new record rather than silently dropping history.
