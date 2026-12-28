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
| GitHub Copilot in VS Code | `copilot` | User or workspace (`.mcp.json`) |
| Windsurf / Cascade | `windsurf` | User only |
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

## Copilot in VS Code and Windsurf

Both adapters are **configuration-tested**: `camp connect` writes and merges the
files described in the official documentation, and the regression tests cover
existing entries, repeat connects, malformed configuration, and previews. No live
IDE session with a Copilot or Cascade model has been exercised, so a generated
configuration is not evidence that the agent follows the Camp workflow.

```sh
camp connect copilot windsurf --profile work
```

| | GitHub Copilot in VS Code (`copilot`) | Windsurf / Cascade (`windsurf`) |
|---|---|---|
| User scope | `$COPILOT_HOME/mcp-config.json` (default `~/.copilot/mcp-config.json`); instructions in `copilot-instructions.md`; skill in `skills/using-agent-camp` | `~/.codeium/windsurf/mcp_config.json`; managed block in `memories/global_rules.md`; no skill (no documented location) |
| `--project` | `.mcp.json`, `.github/copilot-instructions.md` (an existing nonempty `AGENTS.md` receives the block instead), `.github/skills/using-agent-camp` in the workspace | Refused before writes: Windsurf documents only user-level MCP configuration |
| After connect | Reload the window and start a new Copilot chat. For a workspace install, approve the workspace MCP server when VS Code asks. | Restart Windsurf. |
| Verify | `Chat: Open Customizations` → MCP Servers lists `agent-camp`; a new chat shows a Camp tool call for a Camp task. | Cascade's MCP server list shows `agent-camp`; a new Cascade conversation calls a Camp tool. Tool approvals stay manual. |
| Refused input | A launcher path containing `${`, because VS Code interpolates it. | A launcher path or profile name containing `$`, because Windsurf interpolates `${env:...}` and `${file:...}`. |
| Limits | Only the VS Code Copilot harness is targeted. Copilot CLI, JetBrains, and cloud agents share neither this verification nor these instruction paths. | `global_rules.md` is limited to 6,000 characters; `connect` refuses instead of writing a file Windsurf would truncate. Team allowlists may block the server. |

Remove the connection like the others: delete the `agent-camp` entry, the
`using-agent-camp` skill directory (Copilot only), and the managed block between
the Camp markers.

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
