# Reviewed backup, fork, and owner handoff

`session-map transfer` runs the installed [Bay transfer commands](https://github.com/shahzadlone/bay/blob/main/docs/reference/transfer.md) **locally**. It does not contact a peer, stop a running project, attach a terminal, grant network access, install a host command, or copy data between machines. A portable map is a template for labels and groups, not an instruction to select projects or perform recovery.

Use a trusted Bay installation (`bay` on PATH, or absolute `SESSION_MAP_BAY`), a trusted `BAY_HOME`, private local storage, and a **separate operator-owned 32-byte binary key file** without group/other access. Never paste the key into a command, plan, map or chat. Example preparation, with a new key name:

```sh
umask 077
# Select the intended BAY_HOME first. For a new registry, explicitly:
bay init
mkdir -m 700 /secure/new-key-directory
bay keygen /secure/new-key-directory/transfer.key
key=/secure/new-key-directory/transfer.key
```

Select the intended local `BAY_HOME` and explicitly run `bay init` first if it is new. Transfer refuses an uninitialized or incomplete registry before `bay owner` or `bay list --json`; it never chooses a default move owner. Keep this registry in place throughout the review and operation. `--projects` always selects explicit **Bay registry IDs**, never map entry labels, entry IDs, a current folder or its binding. Backup and move preparation do not require a matching map.

Use Bash arrays below so the same arguments reach `plan` and `apply`. Read the emitted JSON, checking the registry owner, archive path/hash, source and target IDs, destination/map and effects; then **manually** copy `confirm_sha256` into `reviewed`. Do not pipe an unexamined digest to apply. Each review is bound to its normalized intent, key bytes, selected input facts and output parent directory. A mismatch requires a new review. No transfer/launch command is run by `plan`.

## Backup: keep the original writer

```sh
bay stop research                          # separate, deliberate operator action
args=(backup --projects research --archive /backup/research.bay --key-file "$key")
session-map transfer plan "${args[@]}"
read -r reviewed                           # paste digest from reviewed plan
session-map transfer apply "${args[@]}" --confirm "$reviewed"
bay verify --key "$key" /backup/research.bay
```

This uses `bay export` for one explicit stopped, non-worker Bay ID. It does not invoke a changing registry-wide `--all` selector. The original remains usable. `verify` authenticates the whole stream and inventory but cannot attest that a guest will boot or that it contains the work you expected.

## Restore a backup: always an independent fork

At the destination, obtain the key separately from the ciphertext. `--projects` must match **every** verified Bay project ID; extra or missing members fail before import. These are Bay IDs, not Session Map entry IDs. Verify the archive's provenance: anyone holding the key can produce a valid archive containing executable guest code. Choose an unused target ID, even if the original registration is missing or its disk was lost. Use an unused `--map-out` path in an existing trusted directory. Never overwrite the original map.

```sh
args=(fork --projects research --fork recovered-research --archive /backup/research.bay
      --key-file "$key" --map-out /maps/recovered.json)
session-map --map /maps/original.json transfer plan "${args[@]}"
read -r reviewed
session-map --map /maps/original.json transfer apply "${args[@]}" --confirm "$reviewed"
session-map --map /maps/recovered.json list
bay status recovered-research
```

For a multi-project Bay backup, use the prefix form and enumerate the complete inventory:

```sh
args=(restore --projects api,db --fork-prefix recovered- --archive /backup/library.bay
      --key-file "$key" --map-out /maps/restored-library.json)
session-map --map /maps/original.json transfer plan "${args[@]}"
read -r reviewed
session-map --map /maps/original.json transfer apply "${args[@]}" --confirm "$reviewed"
```

These issue `bay verify`, then (only after confirmation) `bay import --fork NEW_ID` or `bay import --fork-prefix PREFIX`. The target must not already be registered. New IDs may not collide with **any source** in the archive. The new map preserves matching route labels, entry IDs and ancestors, drops unrelated routes and recipe hints, and adds plain Bay leaves for verified projects absent from the template. If the template does not exist, every target gets a plain leaf. Existing private bindings, presenter pins and peer approvals are not copied; stale approvals at the output path are refused.

## Move: retire one writer, accept on one actual owner

1. Run `bay owner` **on the destination registry**, and authenticate that public owner ID out of band. Check the project ID is unused there (`bay list --json`); the source cannot verify that remotely.
2. At the source:

   ```sh
   bay stop research
   read -r owner                  # destination's 32 lowercase hex characters
   args=(prepare-move --projects research --owner "$owner" --archive /handoff/research.bay --key-file "$key")
   session-map transfer plan "${args[@]}"
   read -r reviewed
   session-map transfer apply "${args[@]}" --confirm "$reviewed"
   ```

   This calls `bay move --to OWNER`. **Bay durably retires the source before publishing an importable handoff.** Failure may still mean retirement. Do not clear tombstones or switch destinations. Inspect the output; if necessary re-plan the same project and owner with a fresh output path. There is no automated transport or distributed locking.
3. Transfer the ciphertext externally, preserve the portable template separately, and deliver the key by a separate authenticated channel. On the destination:

   ```sh
   owner=$(bay owner)
   args=(accept-move --projects research --owner "$owner" --archive /incoming/research.bay
         --key-file "$key" --map-out /maps/moved.json)
   session-map --map /maps/original.json transfer plan "${args[@]}"
   read -r reviewed
   session-map --map /maps/original.json transfer apply "${args[@]}" --confirm "$reviewed"
   bay status research
   session-map --map /maps/moved.json list
   ```

   The verified move destination, requested owner and actual registry owner must agree. `bay import` receives **no fork flags**: it restores only the original ID and handoff generation. Acceptance does not authorize the source to reopen. To attach from a different machine, explicitly configure a private `session-map peer bind` for the destination host key, identity, owner, generation and project, then use `peer inspect ENTRY` / `peer attach ENTRY` for an already-running target. An archive or a copied map cannot establish that trust.

## Storage, failure, and verification limits

* `plan` and `apply` each take a private streaming copy of the selected regular ciphertext in `$TMPDIR` (system temporary directory by default), hash it and have Bay authenticate **that same copy**. Allow space for the encrypted archive and Bay's own import staging. Using a snapshot rather than just holding the original fd protects against both renaming and in-place edits. Key staging uses a private mode-0600 copy in a private `/dev/shm` tmpfs directory. Bay argv contains a fixed fd-relative key filename, not secret bytes or the operator's key filename. Normal success/failure cleans both staging areas; an uncatchable process termination can leave temporary files for operator cleanup.
* Public CLI observations are not locks. Avoid concurrent lifecycle changes while reviewing/applying. Bay remains responsible for locked source eligibility, cold-disk checks, owner fencing, target collisions and receipts. No `bay open/start` is issued. Bay's own native snapshot restore may **boot offline transiently** and then stop before publishing a stopped registration. Guests, network grants and terminal sessions are not automatically resumed.
* No new map is published on failed import. Bay may already have restored some members: inspect `bay list --json`, retain the exact archive and use Bay's documented receipt-based retry procedure. Session Map deliberately refuses a fresh transfer over an existing registration. A map publication failure *after successful import* does not roll back Bay; inspect the registry before recreating routes. For a prefix fork, `bay verify --key "$key" ARCHIVE > inventory.json` followed by `session-map --map TEMPLATE fork-map --prefix PREFIX inventory.json` prints routes for the template matches. For a single arbitrary fork ID, add a Bay leaf to a fresh map. Never delete a receipt or re-enable a retired source to force a retry.
* The integration fixture exercises real Bay verification of a synthetic authenticated archive, plan revalidation, and failing import with no native backend. It is not a VM restore, bootability, cross-host transport, or private-session continuity test. For end-to-end disk recovery, use Bay's independent source-loss drill before retiring the only known good copy.
