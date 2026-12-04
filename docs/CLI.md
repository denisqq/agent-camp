---
slug: /cli
---

# Command-line reference

Use `camp COMMAND --help` or `camp-server COMMAND --help` for current flags and
defaults. The npm package installs both executables.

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
