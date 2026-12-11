# Working on Session Map

Start a new development session at this repository root. It owns the Linux terminal picker, portable map format and machine-local approvals. Read the [user flow](README.md), [current CLI contract](docs/reference.md) and [original design](docs/design/original-contract.md) in that order. No parent checkout or previous conversation is required.

- With Go 1.24+ on `PATH`, run `make build check test` here. The picker tests use disposable maps and Linux PTYs. For manual trials use fresh `XDG_CONFIG_HOME` and `XDG_STATE_HOME`; do not launch a user's real bound commands.
- Keep local execution explicitly labeled unconfined. A portable map must never carry host launch authority. Preserve the distinction between choosing a project, restoring its disk and authorizing a new checkout.
- [Bay](https://github.com/shahzadlone/bay) is an optional CLI integration, not a compile-time dependency. VM lifecycle belongs there. Cross-backend measurements and their limits belong in the [experiment notebook](https://github.com/shahzadlone/notes/tree/main/experiments/bay).
