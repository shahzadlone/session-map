# Focus existing work in Herdr or Rex

`session-map open ENTRY` uses the current terminal. A presenter pin is a separate, optional shortcut: **focus this already-open pane or block**. It does not run the entry, resume an agent, attach a viewer, switch an OS window, or create a terminal. Plain terminal use needs neither multiplexer installed.

Use the 32-hex **map entry ID** for `ENTRY`, not a Bay project ID or display name. Use the same `--map FILE` on each invocation if you use a nondefault map.

| Command | Effect |
| --- | --- |
| `presenter pin ENTRY herdr SOCKET PANE` | Verify one pane, then save or replace the local pin. |
| `presenter pin ENTRY rex SOCKET SESSION BLOCK` | Verify one placed block in the exact session, then save or replace the local pin. |
| `presenter inspect ENTRY` | Report a fresh observation without changing focus. |
| `presenter focus ENTRY` | Reverify the pin, then change focus **on that server**. |
| `presenter unpin ENTRY` | Forget the private pin, even offline. The target stays open. |

Run these after `session-map`, e.g. `session-map presenter inspect "$entry"`. Pin one leaf at a time. There is no automatic “latest” match, server discovery, screen capture, or fallback to another pane, host, or launch command.

## Herdr: pin the current pane

From the intended Herdr pane, with `entry` set to your map entry ID:

```sh
session-map presenter pin "$entry" herdr "${HERDR_SOCKET_PATH:?need the Herdr API socket}" "${HERDR_PANE_ID:?need the pane ID}"
```

Alternatively supply the absolute path to the intended **API** socket and the pane's exact ID (e.g. `w1:p2`), from `herdr --session NAME status server --json` and existing pane metadata. Do not use the client socket or infer an ID from the tab order. Once pinned, `inspect` and `focus` work from an ordinary terminal; they do not rely on that terminal's environment to select a server.

Herdr pane IDs are scoped to a server. Session Map checks the connected Linux socket peer against the trusted `herdr` executable on `PATH`, verifies its user and process lifetime, and checks the terminal ID from `pane.get`. It also verifies the peer on the **actual** `pane.focus` connection before sending the request. Two sessions can both contain `w1:p1`; a replacement server doesn't inherit the pin. Forwarded sockets, an inaccessible `/proc`, an upgraded binary that no longer matches the running server, and stale pane/terminal identities are refused. This is a local same-user feature, not authentication against a malicious process running as you.

## Rex: pin a placed block

Use the **Superlogical Rex** CLI on `PATH`, not the unrelated Perl tool. Supply the absolute filesystem path of the intended Rex Unix socket (not a host label, TCP address, or `unix://` URI), and full native `session:UUID` and `block:UUID` values. Inside a local Rex terminal, `REX_BLOCK` names that terminal's own block; the selected block's session ID is in `rex block inspect --json`. For example, with `socket` already set to the intended path:

```sh
session=$(rex --autostart=false -S "unix://$socket" block inspect -s "${REX_BLOCK:?}" "$REX_BLOCK" --json | jq -er .session_id) &&
  session-map presenter pin "$entry" rex "$socket" "$session" "$REX_BLOCK"
```

Session Map uses `--autostart=false` and an explicit Unix endpoint. On **one control connection**, it checks the selected full IDs, server instance UUID, and block placement in that session. Only then can it call `session.focus_block` with those exact IDs. A label, suffix, index, detached block, wrong session, or restored server instance is not a match. A client observing the session can see its new focus; this does not attach any client. Native SSH, Tailscale, and graphical client switching are not implemented.

## What inspection tells you

`inspect` emits JSON. `verified` means the exact bound target answered **now**, not that a conversation is recoverable there. `observed_at` is the local observation time (UTC); `source` identifies the evidence. On Herdr, `focused` and the recognized agent's reported `activity` come from pane metadata. Unknown or absent activity stays `unknown`. On Rex, block presence is **not** agent activity: `activity` is `unknown`, and `focused` is omitted rather than guessed. A stale or unreachable target returns a nonzero exit status; a failed live inspection emits `verified:false`. Review the intended target and explicitly pin it again after a server restart.

Socket paths, backend IDs, and server/terminal identities live only in owner-private state under `$XDG_STATE_HOME/session-map`, keyed by absolute map path and stable entry ID. A rename or reparent keeps the pin; a copy at another filename does not inherit it. Pinning is not authorization to launch a local command or evidence that the pane's occupant is the intended agent. Do not share a pinned map pathname with untrusted writers.

For local and container entries, the pin also records a fingerprint of the complete private launch binding, including the selected conversation or container. A target can be pinned while an entry is unbound. Binding it later, or changing or revoking an existing binding, makes the old pin unusable while the fingerprint differs. Explicitly pin the intended target again.

## Compatibility and tests

Exercised on Linux with **Herdr 0.9.5 / socket protocol 22** and **Rex 1.0.1 / API revision 31** using disposable, headless local servers. The integration tests switch between split panes/blocks, inspect focus without reading terminal contents, refuse a second Herdr server with the same pane ID, and refuse a restored Rex server with the same session and block IDs. Graphical clients, remote transports, and other versions were not exercised. To repeat with trusted local binaries (no existing server needed):

```sh
SESSION_MAP_TEST_HERDR=/absolute/path/to/herdr SESSION_MAP_TEST_REX=/absolute/path/to/rex \
  go test ./internal/sessionmap -run '^TestPresenter' -count=1
```

Upstream references: [Herdr socket API](https://herdr.dev/tui/docs/socket-api/) · [Rex CLI targets and stable IDs](https://www.superlogical.com/rex/docs/automate/cli) · [Rex control API](https://www.superlogical.com/rex/docs/reference/api) · [Rex Lua control connections](https://www.superlogical.com/rex/docs/automate/lua-scripts).
