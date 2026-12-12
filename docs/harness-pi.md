# Continue one Pi conversation

Use this for a **local, unconfined** Pi launch. A portable map or imported transcript is not permission to run Pi. The checkout, executable, configuration and extensions must be trusted separately.

```sh
session-map harness pi inspect "$journal"
# Inspect prints the exact path, UUID and native working directory, not messages.
entry=$(session-map add local 'Continue the selected Pi conversation')
session-map harness pi bind "$entry" "$checkout" "$journal"
session-map open "$entry"
```

Choose an existing `.jsonl` file yourself. The approved command is `pi --session /absolute/path/to/that.jsonl`, run in the approved checkout. Set `SESSION_MAP_PI` to a trusted absolute executable path to override `pi` from `PATH` at bind time. The checkout must resolve to **exactly the cwd recorded in the header**. There is no cwd override, latest-session search, ID/prefix lookup, picker, creation-if-missing, or native fork. Replacing the selected file is not a way to switch sessions. The executable, journal and their directories must remain under your control up to and during launch; checks cannot fence an unrelated writer.

### Transfer the data, not the authority

Stop writers first. Move/recover your checkout separately; it is not in the bundle. Use a private transfer channel and verify a digest obtained independently if the bundle crosses a trust boundary.

```sh
session-map harness pi pack "$journal" "$new_bundle"
# Keep the UUID printed by pack. On the destination:
session-map harness pi unpack "$bundle" "$uuid" "$checkout" "$new_journal"
session-map harness pi inspect "$new_journal"
# Bind explicitly on this machine only once satisfied.
```

The destination journal's **filename/location may change**, but `CHECKOUT` must still resolve to the recorded absolute cwd. Pi uses that cwd for tools and project configuration. Unpack does **not** rewrite it, make a fork or follow Pi's missing-directory prompt. If the checkout cannot be restored at that path, this exact-resume workflow is unavailable. Pi's own interactive fork is a different conversation, not the same identity. Copies retain the same UUID: stop the old writer; local Session Map leases do not fence direct Pi launches or another machine.

The bundle is unencrypted. It contains a format/version marker, SHA-256 and the bytes of **one** native Pi JSONL journal. Imports check the digest, expected UUID and approved cwd before publication. SHA-256 detects corruption, not a malicious sender. Data includes all branches, embedded base64 images, tool output and persisted extension state. Any secrets already **in the transcript** go with it. No asset paths, `parentSession` paths, extension dependencies, credential files, cache, agent home, checkout files or environment are followed or copied. An extension referencing external files still needs those files separately. Neither command runs Pi or hooks, opens a session or changes a binding. New outputs are mode 0600 in an existing trusted directory; existing files and symlinks are not overwritten.

### Compatibility and limits

This reads the [Pi native session format](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/session-format.md), not OMP's optional title record. The first physical line must be a Pi session header with a full lowercase UUID, RFC3339 timestamp and absolute cwd. Pi also supports custom string IDs; Session Map does not approve them. Versions 1–3 are supported (missing version means 1); opening legacy journals in Pi can migrate them in place. `inspect` checks the header. Bind/open and pack/unpack additionally require parseable UTF-8 JSONL entries of known kinds and valid tree ancestry in v2–3; they do not treat skipped malformed lines as recovered history. Limits: 64 KiB header, 64 MiB per record, 1 GiB journal. Unknown future formats are refused.

Reference release: `@earendil-works/pi-coding-agent` **1.9.1**, pinned by Bay's `images/optional/pi/package-lock.json`. Its SDK generated two different sessions for the same disposable checkout. Under network isolation, without credentials, the release CLI's `--session` with the older file and RPC `get_state` / `get_messages` returned that exact path, UUID, message and embedded image. A second test packed and unpacked a selected journal and verified the landed path, UUID and image through those same RPC calls. No model call was needed.

To repeat the round-trip release test on Linux, put Node ≥22.19 on `PATH`, set `SESSION_MAP_TEST_PI_1_9_1` to the absolute executable from an isolated locked install, and run `go test ./internal/sessionmap -run '^TestPiReleaseRoundTripRPC$' -count=1`. The test uses a disposable home, Pi's offline mode, no extension discovery and `unshare -Urn` (requires user namespaces).
