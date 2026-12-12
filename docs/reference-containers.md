# Open an existing rootless Podman container

A **ROOTLESS CONTAINER** entry returns to one existing interactive workload and its named local volume. It is **not a Bay VM**: the workload shares the Linux host kernel. It is also **not LOCAL UNCONFINED**: the route never runs the guest command as your host user.

## Choose and review the target

Start with a container you already provisioned, started and tested under your own non-root Podman installation. Session Map does not discover containers or enroll, create, pull, clone, restore, delete or repair them. Never authorize an executable or container supplied by an untrusted checkout.

```sh
entry=$(session-map add container 'Offline notebook')
# Use your trusted local Podman, and a container you chose (not an image).
cid=$(/usr/bin/podman --remote=false container inspect --format '{{.Id}}' notebook)
session-map container bind "$entry" "$cid"
session-map container inspect "$entry"
# Review the full ID, exact primary argv, guest cwd, volume, destination and action.
session-map container open --reviewed "$entry"
```

`container bind` requires the **full 64-character lowercase ID**, never a name, tag or prefix. The default executable is `/usr/bin/podman`, not a `PATH` lookup. For a trusted nonstandard installation, use `container bind --podman /absolute/path/to/podman ENTRY FULL_ID`. Binding and inspection print review JSON; neither starts a container. The picker offers a second-Enter launch review; plain `session-map open ENTRY` is not a substitute for that review.

For a **running** container the adapter attaches to its primary process. For an **exited/stopped** container it starts that same container and attaches to its original primary process. Neither path runs `podman exec` or launches a second agent. A stopped primary process starts from its **entrypoint**, not from saved RAM or a terminal transcript. Choose a workload that knows how to use its persistent files on restart. Use Podman's detach keys (normally Ctrl-P, Ctrl-Q) to leave an attached workload running; exiting its primary program stops it. Podman returns the target's status to the calling shell. No failed inspect, attach or start changes the backend.

Only the entry ID, name, nesting and kind `container` travel in the map. The approval pins the local client executable, its home/XDG locations, full container ID, inspected image, primary process configuration and storage identity. It is private and scoped to the **absolute map filename + entry ID**. Renaming or moving the entry within the tree keeps it. `session-map unbind ENTRY`, removal, or retargeting revokes it; these operations do not alter the container or volume. Rebinding after a client upgrade or storage migration is an explicit new authorization.

## Accepted profile

This adapter has a deliberately small supported profile. A conventional Docker-compatible `inspect` result or just a container name is insufficient.

- **Engine:** local Linux Podman, non-root caller, reported rootless and seccomp enabled, non-transient standard `vfs` or `overlay` storage. The client always receives `--remote=false`, pinned absolute home/config/data/runtime locations and a fixed system `PATH`. It does not inherit connection variables, Docker/SSH/agent sockets, `LD_PRELOAD`, provider tokens or environment-based Podman overrides. Runtime hooks and subscription mounts are disabled on its Podman invocations. The trusted Podman installation still reads its own local configuration.
- **Container:** a standalone, previously started, interactive TTY container (`-it`); read-only root (`--read-only`); `--network=none`, private process/IPC/UTS/cgroup namespaces, `--cap-drop=all`, and `--security-opt=no-new-privileges`. No privileged mode, host namespaces, extra devices, extra capabilities, pod membership, secrets mounts or automatic removal. Use a normal image-backed rootfs, not an arbitrary host rootfs.
- **Storage:** exactly one initialized, writable, **named** local volume (such as `notebook-data:/work`), no driver options, external filesystems, subpaths, anonymous/image volumes, or extra user mounts. A bind of a checkout, host home, management socket or any other host path is refused, even read-only. Podman must no longer mark the volume as awaiting first-use copy-up. Provision and test the volume outside Session Map before binding; the adapter never initializes missing data. An application using `/work` should actually store its state there.
- **Evidence:** Session Map checks Podman's container/volume reports, the existing storage directories, and the effective local OCI configuration including runtime-added mounts, capabilities, seccomp, namespaces and hooks. Only the verified volume and recognized Podman system mounts are accepted. No OCI spec yet, unreadable storage, unknown driver/configuration, a changed executable or replaced directory means **refuse**, not “start fresh.” `container inspect` performs the same checks again without attaching. `list` does not invoke Podman.

On a refusal, inspect the chosen container, volume and local Podman store independently. Recover missing data first. Do not substitute a newly created container merely because it has the old name. This route checks filesystem **identity and presence**, not content integrity, application consistency or conversation recovery. A workload can erase files in its volume. It is not a backup and it does not protect against a compromised host, malicious same-UID process, untrusted Podman configuration, or concurrent host-side storage administration. Keep management sockets, secrets and host services out of the volume itself. Do not change the store or its configuration concurrently with launch.

## What was exercised

A disposable, offline Linux trial with Podman 6.2.1, `crun`, rootless single-UID namespaces, fresh home/runtime/storage directories and a locally imported synthetic image exercised both `vfs` and `overlay`. Starting the original stopped process incremented a counter on a named volume. Attaching to the already-running process did **not** increment it again. Temporarily moving the underlying volume directory made reviewed open refuse without recreating it. A container with an additional read-only bind of a synthetic host directory was refused and no binding was saved. This was not a Docker daemon, a remote Podman machine, or a proof of isolation against kernel exploits. Deterministic adapter tests also cover missing evidence and rejected mount/security configurations.

[Session Map reference](reference.md) · [Podman container inspect](https://docs.podman.io/en/latest/markdown/podman-container-inspect.1.html) · [Podman volume inspect](https://docs.podman.io/en/latest/markdown/podman-volume-inspect.1.html)
