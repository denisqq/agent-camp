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
| Microsoft Freehand | `freehand` | User only |

| Kiro | `kiro` | User or project (`.kiro/` tree at both levels) |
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

## Microsoft Freehand

The `freehand` adapter writes the user-level files Freehand documents under
`~/.freehand/` (or an absolute `$FREEHAND_HOME` for an isolated profile). It is
**configuration-tested**: the MCP entry has the shape `freehand mcp add` writes,
and regression tests cover existing entries, repeat connects, malformed
configuration, and previews. No live Freehand session has been exercised, so a
generated configuration is not evidence that the model follows the Camp
workflow.

```sh
camp connect freehand --profile work
```

| | Freehand (`freehand`) |
|---|---|
| Scope | User only: `~/.freehand/config.json`, `mcp_servers` entry; managed block in `~/.freehand/AGENTS.md`; skill in `~/.freehand/skills/using-agent-camp/` |
| `--project` | Refused before writes: a repository cannot add MCP servers to Freehand |
| Entry shape | `command` and `args`, started by Freehand for each call; no transport `type` |
| How the agent reaches Camp | Freehand gives the model one tool, bash. A new session is told the server names, and the managed block says `freehand mcp call agent-camp map '{}'` calls a tool. |
| After connect | Start a new Freehand session: the MCP server list and `AGENTS.md` are read when a session starts. |
| Verify | `freehand mcp` lists `agent-camp`; `freehand mcp tools agent-camp` checks that it answers; `/mcp` and `/status` show it inside a session. |
| Limits | `config.json` that is not valid JSON stops Freehand at startup, so Camp refuses it untouched. Freehand runs commands without asking and has no sandbox of its own; Camp changes no trust or approval setting. A project `AGENTS.md` is read only in folders you trust. |

Remove the connection like the others: delete the `agent-camp` entry from
`mcp_servers` and the managed block between the Camp markers in `AGENTS.md`.

## Kiro

The `kiro` adapter targets Kiro (the Kiro IDE and the `kiro` CLI read the same
`.kiro/` tree) as described in its MCP configuration, steering and skills
documentation. It is **configuration-tested**: the entry follows the documented
`mcpServers` shape, and regression tests cover existing servers, repeat
connects, both scopes, malformed configuration, unowned steering files and
previews. No live Kiro session has been exercised, so a generated configuration
is not evidence that the agent follows the Camp workflow.

```sh
camp connect kiro --profile work
```

| | Kiro (`kiro`) |
|---|---|
| Scope | User: `mcpServers` entry in `~/.kiro/settings/mcp.json`, managed block in `~/.kiro/steering/agent-camp.md`, skill in `~/.kiro/skills/using-agent-camp/`. Project (`--project`): the same three files under the workspace's `.kiro/`. Kiro merges both levels; the workspace entry overrides a same-named user entry. |
| Entry shape | `command` and `args`, following the documented local-server example; no transport `type` and no `autoApprove`, so Kiro keeps asking before each Camp tool call. |
| After connect | Kiro applies `mcp.json` when the file is saved. Start a new Kiro session (IDE or `kiro` CLI) so it loads the steering file and the skill. |
| Verify | In the IDE: the MCP list shows `agent-camp` with its tools; the steering panel lists `agent-camp.md`. Ask for the Camp rules of a space the device may read and confirm a Camp tool call appears and needs your approval. |
| Refused input | A launcher path or profile name containing `$`: Kiro documents `${...}` expansion for MCP `env` values and headers, not for command arguments. A non-empty `steering/agent-camp.md` without Camp markers at the selected level: that file is yours, and Camp leaves it untouched. |
| Disabled server | Kiro stores `"disabled": true` in the entry. `camp connect kiro` writes the entry again without that flag, so a Camp server you disabled is enabled again by a reconnect at the same level. |
| Limits | Kiro documents no environment variable that relocates `~/.kiro/`; the adapter honors none. An `mcpServers` block inside a custom agent definition (agent JSON) takes precedence over both files and is not touched. `.agents/skills/` (Kiro CLI 3.7.1+) is not used because `.kiro/skills/` wins and other harnesses read `.agents/`. Global steering is not read by Kiro Web or Mobile. Windows paths were not exercised. |

Remove the connection like the others: delete the `agent-camp` entry from
`mcpServers`, the `using-agent-camp` skill directory, and the managed block
between `<!-- camp:bootstrap:start -->` and `<!-- camp:bootstrap:end -->` in
`steering/agent-camp.md`. Preserve unrelated servers, steering and skills.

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
