# Import a reviewed project library

`session-map import-map` merges **portable mappings**, not Bay projects. It takes a normal [v1 map](reference.md#edit-without-changing-identity) containing only groups and Bay leaves. Include every parent group, even one already in the destination. A Bay leaf can include a public HTTPS repository URL and the lowercase SHA-256 of a separately reviewed Bay recipe, **together or neither**. Review the actual URL and recipe separately: URL syntax does not prove a repository is public or trustworthy.

```sh
# Initialize the destination first if it doesn't exist. Preview prints every
# proposed row, including ancestors, URLs, pins and already-matching entries.
session-map --map "$destination" import-map "$candidate"

# Alternatively, inspect the machine-readable review before approving.
session-map --map "$destination" import-map --json "$candidate" > review.json
jq . review.json
pin=$(jq -er '.digest' review.json)
session-map --map "$destination" import-map --apply --digest "$pin" "$candidate"
```

`import-map --help` shows flag order. `--json` works on preview or apply; `digest` is the complete preview SHA-256, and `entries` contains all candidate rows with action `add` or `unchanged`. Never substitute an automatically refreshed digest for a stale one: review the new batch first.

## Start from projects already enrolled here

No candidate file or hand-authored entry IDs are needed. Choose **Bay registry** in the picker's library menu, or run:

```sh
session-map import-map --from-bay --parent "$work" --json > review.json
jq . review.json
pin=$(jq -er '.digest' review.json)
session-map import-map --from-bay --parent "$work" --apply --digest "$pin"
```

`--parent` must name an existing group; omit it to place new routes at the root. Existing mappings keep their IDs, groups, labels, sibling order and metadata, even when a different group was requested. Each new route gets the Bay project ID as its display name and a deterministic map-specific entry ID; collisions and stale machine-local approvals refuse the whole batch.

Each invocation reads the already-initialized **local** registry once with `bay list --json`. It does not initialize Bay, probe guests, scan host directories, import host paths, fetch recipes, or contact a remote host. Only the enrolled project IDs become routes. Runtime fields, image, repo, binding, guest settings and conversation data are not copied. Changes to membership, parent choice or the destination map invalidate the review. Runtime phase changes alone do not: this is a review of **mappings**, not a promise a guest can open.

## Merge guarantees

- **Nothing is selected implicitly.** Choose a candidate file or explicitly choose the local registry. File mode does not invoke Bay. Neither mode searches a checkout, silently filters out a local/container row, downloads a recipe, binds a file, starts an agent, or authorizes a presenter or remote host. Existing local entries and their private approvals stay in place.
- **Identity and tree structure are preserved.** Matching an existing map entry ID requires every portable field to match, including name, parent, Bay ID, URL and pin. A Bay ID cannot claim another map entry's identity. Exact matches do not result in new rows or authorization. New rows are appended in candidate order; a child may appear before its parent. The original tree and candidate must each be valid; so must their combined entry count and file size.
- **All or nothing.** A conflict anywhere blocks the batch. A new entry ID already used by a machine-local binding or presenter/peer pin is refused, not silently recycled or revoked. Unsafe private state is an error. No approvals are copied from the source.
- **Review stays attached to this destination.** The digest covers the absolute destination map path and both logical trees, including row order, labels and recipe pins. JSON whitespace alone does not change it. Apply reloads and checks both maps and private state under the map's edit lock, then atomically replaces the destination only if it has new rows. A concurrent edit invalidates the digest. After a successful import of new rows, replaying the original digest fails; a new preview of the same candidate shows only `unchanged` rows.

Imported Bay IDs can be used on this machine only with the usual independent Bay routing checks. Use [`bind-recipe` and `enroll --fresh`](reference.md#fresh-enrollment-from-a-portable-map) only if you deliberately want fresh projects; for prior guest state, use a verified backup instead.
