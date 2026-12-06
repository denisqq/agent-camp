---
slug: /cli
---

# Command-line reference

Use `camp COMMAND --help` or `camp-server COMMAND --help` for current flags and
defaults. The npm package installs both executables.

## Setup entry points

| Command | Purpose |
|---|---|
| `camp setup` | Run the combined setup wizard. Prepare and start a local server, or select an existing server, then configure clients. |
| `camp server setup` | Prepare the instance on this machine. Use `camp server up`, `status`, and `down` for the managed service. Use `camp server serve` to run it in the foreground. |
| `camp client setup` | Connect this device to a saved profile or an existing server and configure the selected agents and integrations. |

Commands under `camp server` operate on the current host. The server runtime also supports direct invocation as `camp-server`.

### Work with a workspace

```bash
camp workspace map --profile PROFILE --json
camp workspace map --profile PROFILE --space SPACE --path / --json
camp workspace read --profile PROFILE --space SPACE --document DOCUMENT --json
camp workspace activity --profile PROFILE --space SPACE --json
```

Continue tree pages with `--cursor`. Continue a document read with its revision and the next line and offset from the response.

`workspace activity` returns the latest visible changes and review events in
one workspace, with author, timestamp, and commit ID. A truncated result covers
only the recent portion of the commit history.

The review commands share the same comments with the agent SDK. Start a session for the selected space, then include its ID when reading discussions or posting a comment.

```bash
camp workspace review start --profile PROFILE --space SPACE --document DOCUMENT
camp workspace review list --profile PROFILE --space SPACE --document DOCUMENT --session SESSION
camp workspace review comment --profile PROFILE --space SPACE --document DOCUMENT \
  --session SESSION --operation-id OPERATION --revision REVISION --start-line 3 --end-line 5 \
  --file comment.txt
camp workspace review reply --profile PROFILE --space SPACE --document DOCUMENT \
  --session SESSION --operation-id REPLY_OPERATION --thread-root COMMENT_ID --file reply.txt
```

Omit line bounds to review the whole revision. Use a distinct operation ID for each new post. An exact retry after a lost response uses the same session, operation, and request.

### Herdr Desktop

Select Herdr in either setup wizard. For an existing profile, run `camp client herdr install --profile PROFILE` and choose **Open Camp workspace** from Herdr's command palette. The panel uses that profile to show the workspace, its documents, and their review threads. In a local Herdr
space, open a workspace's options in the tree and choose **Set as agent default**
to pass that Camp space to new MCP bridges configured with the same profile.
A pin marks the selected default. Existing bridge processes keep the
instructions they received at startup.

Documents open in Herdr's Markdown viewer. Select text and choose **Comment on
line** below the document to start a thread at that revision and line range.
Use **Add a comment…** for the whole revision. Both kinds of threads and their
replies appear in the discussion below the document.

Use the same install command to update the managed files. Run `camp client herdr uninstall` to remove them. User-edited mod files cause the installer to report a conflict.

## Client commands

| Command | Purpose |
|---|---|
| `camp setup` | Open the installation wizard, or configure a local or remote connection using flags. |
| `camp setup agents` | Revisit local agent integration. |
| `camp setup storage` / `camp setup database` | Configure document storage or the control/search database. |
| `camp connect` | Connect one or more agents or reuse a saved connection. |
| `camp invite create` / `camp invite revoke` | Manage one-time device invitations. |
| `camp register` | Register and store a credential through the lower-level flow. |
| `camp doctor` | Check connection and profile health. Add `--write` for a test document write and read. |
| `camp status` / `camp up` / `camp down` | Inspect, start, or stop the local service. |
| `camp config` | Print resolved configuration with secrets omitted. |
| `camp bootstrap` / `camp bridge` | Print agent instructions or run the stdio MCP bridge. |
| `camp workspace` | JSON commands for native integration configuration, map and read, and saving checkpoints. |
| `camp completion` | Generate shell completions. |

## Server commands

| Command | Purpose |
|---|---|
| `camp-server setup` | Prepare persistent configuration and initialize the instance. |
| `camp-server serve` / `camp-server mcp` | Serve HTTP and MCP, or run MCP over stdio. |
| `camp-server init` / `camp-server init-and-serve` | Bootstrap an instance explicitly or at launch. |
| `camp-server token` | Issue an agent token using the admin credential. |
| `camp-server backup` / `camp-server restore` | Stream a workspace backup or restore a workspace archive. |
| `camp-server index` | Rebuild the search projection. |
| `camp-server migrate-control` | Import stopped SQLite control state into an empty PostgreSQL database. |
| `camp-server completion` | Generate shell completions. |

See [Operate a Camp server](OPERATIONS.md) for deployment, backups, and recovery.
