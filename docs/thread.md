# Continue one OMP conversation after moving a checkout

[Session Map reference](reference.md) · Linux · native `omp session pack` / `unpack` (tested with OMP 19.5.1).

A folder can have several conversations. Choose an exact journal, not the most recent one. This is a **local, unconfined host launch**, not a way for a Bay guest, a container, a shared map or an imported transcript to authorize a host process. For guest work, transfer the archive as data and run OMP inside the guest instead.

### Choose the original

```sh
# Give one session bucket explicitly. No home-wide search, no transcript excerpts.
session-map thread list "$old_session_dir"
# Pick a returned absolute .jsonl path and UUID. Don't choose by modification time.
journal=/absolute/path/to/selected.jsonl
uuid=00000000-0000-4000-8000-000000000001  # replace with the selected id
entry=$(session-map add local 'Storage regression')
session-map thread bind "$entry" "$old_checkout" "$journal"
session-map bindings
session-map open "$entry"
```

`list` returns a JSON array of `{id,cwd,path,title?}` from the native header and optional title slot in immediate regular `.jsonl` files. `bind` requires an existing local leaf, a checkout whose canonical path matches the journal's recorded cwd exactly, and the exact existing file (not a prefix or final symlink). It never follows a checkout path suggested by an imported journal. It resolves `omp` from your trusted `PATH`, or set `SESSION_MAP_OMP` to an absolute trusted executable. It stores `omp --cwd APPROVED_CWD --resume EXACT_FILE` plus the expected UUID only in the map's **private machine binding**. There is no `--continue`, `--restore`, `--session-id`, positional prompt, or fallback to a new thread. Retargeting/revocation work as for other local launches. A different existing binding will not be overwritten: inspect it and explicitly `unbind` first.

Header identity and cwd are checked before launch. A same-host cooperating Session Map launch holds a local lock on this native UUID; this is not a cross-machine fence and does not control a direct `omp` invocation. Quiesce all writers before transfer. A direct resume of an OMP copy previously marked `moved` can fork under OMP's own rules; do not select a departed source as the new owner. Trust and protect the journal, executable, checkout, settings, extensions and their parent directories; checks are not a sandbox against processes already running as your user.

### Move the checkout and journal separately

1. Stop the source session. Move or recover the checkout **with the files you need** (dirty, staged, untracked and ignored files are not in an OMP pack). Verify the intended checkout on the destination. A matching Git remote is not an identity check.
2. Export from the old OMP environment so native OMP can read its artifacts and blobs:

   ```sh
   umask 077
   transfer=$(mktemp -d)
   session-map thread pack "$journal" "$transfer/selected.tar"
   ```

   This creates a private **unencrypted** native tar. `pack` never replaces an existing output (including symlinks). Watch stderr for OMP's missing-image warnings. Transfer the tar privately; if it crosses a trust boundary, verify it against an independently obtained digest before importing it. Do not commit journals, archives or bindings to Git.

3. Use the destination's OMP environment. **Review the UUID first.** Native unpack may replace local prefix copies of that UUID anywhere in the active OMP profile, including in the old checkout's session bucket. If any copy diverged it normally creates a fork instead. Back up existing copies; use a fresh destination OMP profile if you must preserve the old profile untouched. Omitting the acknowledgement or naming a different UUID refuses the import before invoking OMP.

   ```sh
   session-map thread unpack --accept-native-merge "$uuid" "$transfer/selected.tar" "$new_checkout"
   ```

   Inspect the JSON: `source_id`, landed `id`, `cwd`, `path`, `identity` (`same-id` / `fork`), and `missing_archive_blobs` (SHA-256s referenced by the packed journals but absent from the pack). A fork is independent, **not** the original UUID. Missing referenced images can make history incomplete even when `unpack` succeeds. No missing hashes is not proof all external files exist. Native diagnostics go to stderr. No binding is created or changed, no session is opened, and no old process is fenced. Preserve the reported fork path if you choose to keep both histories.

4. Choose the returned file explicitly. Continue in the same OMP environment/profile used to unpack, so OMP can find its image blob store.

   ```sh
   landed=/absolute/path/from/the/unpack/result.jsonl
   # Only if replacing an existing approval on this machine:
   session-map unbind "$entry"
   session-map thread bind "$entry" "$new_checkout" "$landed"
   session-map open "$entry"
   ```

   A copied map at a new filename/on a new machine has no approvals to unbind. You can bind a fork to a **different local leaf** instead. After verifying the new owner, keep the previous writer stopped. For a cross-host handoff where a separate source copy remains, native `omp session moved "$journal" --to DESTINATION` marks it stale; resuming that source later forks. This command changes source history and Session Map never runs it automatically. Archives are not a substitute for tested, encrypted backups.
