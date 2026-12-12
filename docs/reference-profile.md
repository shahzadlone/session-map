# Bay profile, network, and entry status

`session-map profile ENTRY [--json]` shows **configured state on the local Bay controller** for one mapped Bay entry, not the guest filesystem or a remote peer. It displays the configured network (`off`, `balanced`, or `open`), image digest, and entry mode (`none`, `exec`, `shell`, `omp`, or `pi`). A legacy empty entry kind is `unspecified`; Session Map does not guess a harness from its command line. Network mode is not a live connectivity test.

| Profile state | Meaning |
|---|---|
| `no-profile` | No selection on this project; no resolution implied. |
| `pending-cold-open` | The selected pin or followed channel resolves to a digest different from the last recorded application (or none was recorded). It is a target for a future successful cold open, not a guarantee of success. |
| `matches-recorded-application` | The resolved digest matches Bay's recorded applied digest. This does **not** check managed links, drift, private overrides, or file conflicts in the guest. |
| `unresolved` | Bay's plan returned no resolved target for the selection. No cause or guest conflict is inferred. |
| `observed-only` | Only registry evidence was available. A pin or channel selection is known, but the current resolved target and whether activation is pending are unknown. |

`following @channel` uses the currently approved channel head as resolved by Bay; `pinned` names immutable profile bytes. The JSON result includes the full validated digests, selection, source, and UTC observation time. Text abbreviates digests. A recorded application is historical controller evidence; the observation time is not the application time.

The query reads the local registry and, when its runtime and project lock are initialized, requests `bay plan --json PROJECT`. Without the prerequisites for a side-effect-free resolution (including an existing profile registry for a selected profile), it reports `bay list --json` evidence only. A missing local registry or project is unavailable, not proof of an empty configuration. No profile is installed, selected, refreshed, published, or applied, no network policy changes, and no guest starts or receives a command. CLI and picker details omit raw arguments, paths, environment, diagnostics, and credentials.
