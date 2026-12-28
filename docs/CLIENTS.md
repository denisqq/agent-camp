---
slug: /clients
---

# Agent clients

Use the [setup wizard](GETTING-STARTED.md) for a new installation. To add
clients to a saved connection, use the profile name printed during setup:

```sh
camp connect codex claude-code --profile work
```

| Client | CLI name | Setup scope |
|---|---|---|
| Codex | `codex` | User or project |
| Claude Code | `claude-code` | User or project |
| Cursor | `cursor` | User or project |
| Hermes Agent | `hermes` | An initialized user profile |
| Gemini CLI | `gemini` | User or trusted project |
| OpenCode | `opencode` or `opencode-v2` | User or project, using the matching MCP schema |
| Windsurf editor (stable) / Cascade | `windsurf` | User only |
| Claude Desktop | `claude-desktop` | Manual configuration |
| Another MCP client | `generic` | Manual configuration |

Camp installs the MCP bridge and, for integrated clients, the workflow skill
and startup instructions. Start a new session after setup. Run `camp doctor`
to check the profile and server. For an existing installation, `--print`
previews configuration and `--project` selects project scope where supported.

Initialize Hermes with `hermes setup` first so its profile has a nonempty
`SOUL.md`. To select a different profile, set an absolute `HERMES_HOME`.
See [client compatibility checks](https://github.com/denisqq/agent-camp/blob/main/docs/evaluations/camp-bootstrap.md)
for the difference between tested adapters and verified live client versions.

Use `camp connect <client> --project --print` to preview project-level changes.
Camp preserves other MCP entries, including Trail-code.

## Windsurf editor

The `windsurf` adapter targets the **Windsurf editor, stable build** (the
`~/.codeium/windsurf` configuration directory). It is **configuration-tested**:
`camp connect` writes and merges the documented files, and regression tests
cover existing entries, repeat connects, malformed configuration, and previews.
No live Cascade session has been exercised, so a generated configuration is not
evidence that the agent follows the Camp workflow.

```sh
camp connect windsurf --profile work
```

| | Windsurf editor, stable (`windsurf`) |
|---|---|
| Scope | User only: `~/.codeium/windsurf/mcp_config.json`; managed block in `memories/global_rules.md`; no skill (no documented skill location) |
| `--project` | Refused before writes: Windsurf documents only user-level MCP configuration |
| Entry shape | `command` and `args` without a transport `type`, following the documented example |
| After connect | Restart Windsurf. |
| Verify | Cascade's MCP server list shows `agent-camp`; a new Cascade conversation calls a Camp tool. Tool approvals stay manual. |
| Refused input | A launcher path or profile name containing `$`, because Windsurf interpolates `${env:...}` and `${file:...}`. |
| Limits | `global_rules.md` is limited to 6,000 characters; `connect` refuses instead of writing a file Windsurf would not load in full. Team allowlists may block the server. |

Not covered — different variants with different files and limits:

| Variant | MCP configuration | Rules |
|---|---|---|
| Windsurf editor **Next** build | `~/.codeium/windsurf-next/mcp_config.json` | Same as stable; not written by Camp |
| Windsurf plugin / Cascade (JetBrains), Cortex-managed | `~/.config/devin/mcp_config.json` or `$XDG_CONFIG_HOME/devin/mcp_config.json`; `%AppData%/devin/mcp_config.json` on Windows | Rule files documented at 12,000 characters each; not written by Camp |

Remove the connection like the others: delete the `agent-camp` entry and the
managed block between the Camp markers.

## Generic MCP

Run `camp connect generic --profile work --print` to print the stdio MCP
configuration. Add it using your client's configuration interface. The generated
launcher uses a locally saved profile. See [MCP and HTTP](API.md) to connect a
client directly to a server.

## Integrations

<a id="superpowers"></a>

- [Superpowers](integrations/SUPERPOWERS.md) connects brainstorming and
  implementation workflows to Camp decisions, plans, and checkpoints.
- [Herdr](integrations/HERDR.md) opens Camp workspaces and document review
  in Herdr Desktop.
