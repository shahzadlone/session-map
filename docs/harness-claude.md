# Continue one Claude Code conversation

Select the **main `.jsonl` transcript**, not a display name, a project directory, a subagent transcript, or the most recent entry in a picker. This is a local, unconfined launch approval. Trust the Claude executable, project, configuration and integrations before binding.

```sh
session-map harness claude inspect "$journal"
entry=$(session-map add local 'Continue the selected Claude conversation')
session-map harness claude bind "$entry" "$checkout" "$journal"
session-map open "$entry"
```

`inspect` reads the selected transcript locally and reports its ID, original cwd and file path, not the messages. The journal must be under `${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects/<encoded-cwd>/<lowercase-uuid>.jsonl`. The adapter matches the encoded bucket **against the cwd stored in the conversation**, not the other way round: paths such as `/work-tree` and `/work/tree` encode alike. The checkout supplied at bind or import must resolve to the **same canonical absolute cwd**. Do not rewrite it to relocate the conversation. A missing checkout needs to be recovered separately.

The approved argv is `claude --permission-mode default --resume /absolute/path/to/UUID.jsonl`, launched in that checkout. This overrides a restored session permission mode; Claude still has its normal local capabilities. `SESSION_MAP_CLAUDE` may select a trusted absolute executable instead of `claude` on PATH at bind time. Use a release supporting **absolute transcript paths**. Session Map does not run an arbitrary executable at bind/inspect time to probe its version. The exact program and journal are rechecked before open; keep them and their parent directories under your control. There is no fallback to a name, ID search, active background agent or latest session.

Anthropic documents why the selector matters: an ID can search the current project, its worktrees, and (since 2.1.223) other projects; a name can open a picker. The absolute `.jsonl` path is a separate documented selector. See the [CLI reference](https://code.claude.com/docs/en/cli-reference#cli-flags), [session lookup and storage](https://code.claude.com/docs/en/sessions#resume-by-session-id-or-name), and [Claude directory](https://code.claude.com/docs/en/claude-directory). The upstream transcript format is internal, not a stable interchange API.

## Transfer conversation messages, not a Claude profile

```sh
session-map harness claude pack "$journal" "$new_bundle.claude-pack"
# Copy the private bundle securely. On the destination, restore the original
# checkout and create its private projects/<encoded-cwd>/ directory first.
session-map harness claude unpack "$bundle.claude-pack" "$uuid" "$checkout" "$new_journal"
session-map harness claude inspect "$new_journal"
```

Take the complete UUID from `inspect` or `pack`. Supply **both** the checkout and the explicit target transcript path; its filename must be that UUID plus `.jsonl`. Use a new destination, never an existing journal or a session with orphaned sidecars. Packing and unpacking do not run Claude or hooks, read plugin/config/credential files, register a binding, or open a session. A fresh explicit bind is needed on the destination machine. New files are mode 0600 and published without replacement; journal/bundle path components must not be symlinks. Stop other Claude writers first. Session Map's local lease cannot fence direct Claude launches or another machine.

**Included:** supported main-chain user and assistant messages with their message IDs, parent links, timestamps, session UUID and original cwd. The transfer projection includes text and common text-based tool calls/results and thinking blocks. Tool inputs and message contents are data, not executed on import. They can contain source code, secrets, private tool output, and model thinking. The bundle is not redacted or encrypted. Its payload digest detects accidental corruption, not a malicious sender; use a trusted private channel and verify an independently obtained digest when appropriate.

**Excluded:** checkout files; credentials, account state, `.claude.json`, configuration, hooks, plugins, MCP configuration, caches, debug logs, settings, permission mode, history/rewind snapshots, provider routing and usage ledgers, branch titles, schedules, tasks, subagents, sidecar directories, and referenced files or external attachments. No home/profile tree is copied. This is **not** a byte-for-byte transcript backup or a promise to reproduce a live agent, tool environment, edited files, or checkpoint timeline.

**Compatibility:** supported Claude Code 2.1.x main-message records require a full session ID, stable absolute cwd, `isSidechain: false`, a valid UUID and parent chain, matching message role, and a timestamp. Known out-of-band metadata can be present without becoming part of the transfer. Local inspection can recognize linked system/progress/attachment rows; transfer refuses them rather than breaking links or replaying additional state. Unknown schemas, sidechains, dangling links, changed cwd, `/cd` or worktree-state records, unsupported or externally backed content, compact-summary/special messages, custom project-directory names, and non-ASCII or hashed (over 200 bytes) project paths are outside the supported subset. Limits: 128 MiB of JSONL, 8 MiB per record, 100,000 records. Use Claude's own `/export` for a human-readable rendering if exact conversation transfer is refused; that rendering is not resumable.

**Release evidence:** the official [Linux x64 package, 2.1.346](https://www.npmjs.com/package/@anthropic-ai/claude-code-linux-x64/v/2.1.346) was downloaded separately, checked against its registry SHA-512 integrity, and reported `2.1.346 (Claude Code)`. In a network-isolated disposable Linux home and checkout, its interactive TUI rendered the selected synthetic conversation under `--permission-mode default --resume ABSOLUTE_PATH`. With a second transcript bearing the same UUID but different text, passing its absolute path displayed the second transcript's text. No login, credentials, prompts or model calls were needed. This tests file selection, not a live authenticated completion. To exercise the opt-in offline release test, point `SESSION_MAP_TEST_CLAUDE_2_1_346` at a verified copy and run `go test ./internal/sessionmap -run '^TestClaudeRelease'` (requires Linux `bwrap` and util-linux `script`).
