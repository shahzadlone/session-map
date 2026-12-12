# Peers: inspect one owner, attach to an existing terminal

A peer is an **operator approval for one Bay project** on another machine. It is not a host inventory, a backup, a move, a wake-up service, or evidence that the remote project is the only copy. `list`, recovery status, the picker and `peer status` do not contact peers. A portable map cannot specify a host, SSH key, command, registry or generation. Nothing in it authorizes remote launch.

## Set up both ends explicitly

On the owner, independently identify the **existing** Bay registry, project slug, registry owner (`bay owner` in that existing registry), and generation (`bay plan --json PROJECT`). Use the same installed Session Map version on both ends. Obtain the server's **Ed25519 host public key** through an independent trusted channel, not an unauthenticated first connection. Supply your own dedicated SSH client key; Session Map doesn't create accounts, install keys, run an SSH server, or search your SSH directory.

Configure the **existing operator's** SSH service to force this particular client key into one command. Example `authorized_keys` line (one physical line, substitute actual absolute paths, owner, generation and client public key; keep the paths shell-safe):

```text
restrict,pty,command="/usr/local/bin/session-map peer serve --bay /usr/local/bin/bay --bay-home /srv/private/bay --msb /opt/bay/msb --project work --owner 0123456789abcdef0123456789abcdef --generation 7" ssh-ed25519 PUBLIC_KEY_OF_DEDICATED_CLIENT
```

`restrict` disables forwarding and user rc; `pty` enables only the terminal needed for an interactive attach. Keep `PermitUserEnvironment no`; do not accept client environment overrides for this account or allow another authorization for this key to grant an unrestricted shell. The host's shell startup, sshd configuration, forced command, Bay binaries, registry and guest image must be trusted. A system `Match`/`ForceCommand` configuration with public-key authentication, `DisableForwarding yes` and `PermitUserRC no` is also suitable. Use `--firmware /ABS/FILE` in the forced command if this registry uses a non-default pinned `BAY_MSB_FIRMWARE`. The endpoint requires an already initialized, canonical, private Bay home and its runtime layout. It will not enroll a missing project or initialize a missing registry.

On the client, specify both the entry's stable ID **and** the independently approved Bay ID:

```sh
session-map peer bind --host peer.example.org --port 22 --user operator \
  --host-key /secure/peer-host.pub --identity /secure/private/peer_ed25519 \
  --project work --owner 0123456789abcdef0123456789abcdef --generation 7 "$entry"
session-map peer status "$entry"     # offline: unobserved until first inspection
session-map peer inspect "$entry"    # explicitly contact just this peer
session-map peer refresh "$entry"    # same fresh check
session-map peer attach "$entry"     # real stdin/stdout terminal required
session-map peer unbind "$entry"     # offline; never closes a guest or edits SSH keys
```

Use a literal DNS name or IP, a separate SSH username and an absolute canonical identity path in an operator-owned private directory. The `--host-key` file must contain one `ssh-ed25519` public key, not a fingerprint, private key or known_hosts listing. Bind is offline. It records **public** host-key bytes, the identity pathname and expected owner/generation privately, keyed by absolute map path, entry and Bay target. It does not copy private key bytes. A rename or reparent keeps the pin; a copy at a different map path does not. Treat the private state and the key as operator authority, outside agent access. Same-UID processes are not isolated by file modes. Ordinary OpenSSH key revocation on the server remains available independently of the local binding.

## Reading the evidence

Commands return JSON with the approved host/project/owner/generation, `state` and the local UTC `observed_at` (omitted before any observation). `running-observed` means Bay's registry and native runtime agreed at the time of the check, **not** that a conversation, terminal, or model is currently active. `stopped-observed` never authorizes a cold open. `blocked` includes missing disks, workers and unresolved lifecycle state; it does not prove absence. `pin-mismatch` includes a changed registered identity or generation. `unavailable` includes a missing server, unsupported registry/runtime, refused key, invalid response and timeout. Failures replace an earlier successful observation; inability to refresh is never promoted to live evidence. Inspect/refresh exit nonzero on unavailable or changed identity. Even a successfully refreshed observation is historical by the time it is displayed.

An owner transfer or generation change requires independent review and reconfiguration on **both** ends, not an automatic pin update. Do not use a peer pin as a distributed lock, or infer that unbinding it fences the remote writer.

## Why attach does not run `bay open`

The client uses `/usr/bin/ssh`, explicit Ed25519 identity and an exact host-key pin. It doesn't use your SSH configs, agents, password prompts, proxy commands, multiplexed masters, local command escapes, forwarded ports, environment, X11 or agent sockets. The private key must work in batch mode; use an appropriately restricted dedicated key, not a general operator login. A short-lived private known_hosts file scopes verification to that key, with strict checking and no updates. The connection timeout is four seconds and an inspection is bounded to twelve seconds. Interactive sessions have SSH keepalives, not an elapsed-session timeout. Remote request words are fixed protocol tokens and restricted project/hex/decimal identifiers; no local path, entry name, shell snippet or credential is sent. Without the forced command the requested program is `/bin/false`.

Attach first obtains a fresh observation, then requests the exact observed backend on a **new, separately authenticated** terminal connection. On that connection, the endpoint checks the approved registry marker, registered record and fresh `bay plan --json PROJECT`; it reacquires Bay's existing per-project flock and rechecks registration, generation, random VM name, phase, absence of a replacement journal, and that the project isn't a moved target or worker. A busy lock, changed backend or contradictory state means refuse. The project lock is held until detach: finish the terminal connection before attempting Bay maintenance for that project.

Inspection understands Bay's v1 registry/plan. **Interactive attachment has a narrower compatibility gate**: the lock layout is a controller implementation contract, not a promise made by any binary that prints `bay 0.1.0`. In the terminal request the server hashes both executable fds and runs those same fds. The qualified Linux x86-64 releases are:

| Component | SHA-256 |
| --- | --- |
| Bay, clean revision `eb9b79301b10ad8d24a1bdbaf73a261bae88435e`, reproducible `make build` using Go 1.27.5 | `0e6720be3bd201a019d800fe653968caf1e209220bd8736d2325290b2614e2f7` |
| microsandbox CLI v0.8.4 | `bf62cd2341690ae109d95f43dc1e7fffc5c2848710e28c40556e51d9e97b430a` |

Use canonical executable and firmware paths with root- or operator-controlled files and ancestors. An unreviewed controller upgrade may still report read-only status but cannot inherit the attachment qualification. No override enables an unqualified build.

The only terminal operation is MSB's **running-sandbox-only** `--local exec --tty EXACT_VM`, running Bay's unprivileged guest `exec -- /usr/bin/tmux -N -S /home/dev/.bay/tmux.sock -f /dev/null attach-session -t =bay`. `-N` forbids starting even a tmux server. No host management socket, credential or SSH agent is forwarded into the VM. There is no general host-shell, guest-argv or VM-management RPC. A vanished VM or missing guest session fails; no recovery shell or harness is substituted. On supported Bay images, `Ctrl-b d` detaches. Unbinding a route does not stop the guest.

The host's ordinary `bay open` and `bay exec` can boot a stopped VM. Even the guest helper's `attach` can start a manual shell for an absent terminal in `none` mode. Checking status and then running any of these is **not** an attach-only operation. If the installed adapter cannot establish the stricter contract above it refuses instead; there is no compatibility fallback.

## Disposable transport check

`TestPeerLoopbackSSH` runs real system OpenSSH against an ephemeral, loopback-only `sshd` for the current operator. It uses throwaway keys, a masked home, an isolated server network namespace, a restricted command, a new real Bay registry and **no guest VM**. It checks a missing disk, a changed generation, host-key rotation and an unavailable server. No production SSH service, personal keys, account provisioning or agent is required. Run on Linux with OpenSSH server/client, `bwrap`, a supported `/home` operator account and the two trusted absolute executable paths (keep them outside `/home`):

```sh
SESSION_MAP_TEST_PEER_BAY=/opt/bay/bin/bay SESSION_MAP_TEST_PEER_MSB=/opt/bay/msb \
  go test ./internal/sessionmap -run '^TestPeer' -count=1
```

The repeatable test exercises authentication, evidence, and an SSH PTY's refusal to attach to a genuinely missing runtime. `TestPeerQualifiedExecutables` checks the actual qualified binaries and rejects changed controller bytes.

**Separate live trial:** one disposable, network-off 384 MiB / one-vCPU Bay shell was exercised through a real loopback SSH PTY. The client read a variable set only in the already-open shell, detached with `Ctrl-b d`, and Bay reported the same pane. After the operator removed that terminal, attach did not create a replacement. After `bay stop`, refresh reported `stopped-observed`, attach refused, and the runtime remained stopped. The trial ran under a two-GiB, one-CPU cgroup cap with swap disabled and bounded teardown. No personal sessions, model turns, remote accounts, or host mounts into the guest. This is not evidence of a two-laptop deployment, disaster recovery, distributed ownership or fleet capacity.
