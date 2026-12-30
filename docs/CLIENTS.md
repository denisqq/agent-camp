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
| ZCode (Z.ai) | `zcode` | User or workspace (workspace servers need trust) |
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

## Reconnect and ownership

`camp connect` replaces an entry under the Camp server name only when that
entry is provably Camp's own: Camp's key shape, the arguments
`bridge --profile <name>`, and a command that is the launcher of the profile
being connected, the launcher recorded in another saved Camp profile, or a
regular file with the same contents as the current launcher. Anything else —
another program with similar arguments, an old launcher path that no saved
profile uses, a symlink, extra keys such as `env` or `tools` — is refused before
any file is written, with the existing entry left untouched; rename or remove
it and connect again. A reconnect never re-enables a server you disabled where
the client documents a disabled flag (OpenCode `enabled`/`disabled`, Codex
`enabled = false`); the result says so and how to enable it again. The result
text also names the profile a replaced entry pointed at and whether the
launcher path moved.

Camp checks the skill file separately. To update an earlier `SKILL.md`, it
looks for `name: using-agent-camp` in the YAML frontmatter and the original
Camp heading at the start of the body. If you have your own skill at that
path, move it to a different directory before reconnecting.

## ZCode (Z.ai)

The `zcode` adapter targets ZCode, the agent harness of Z.ai, as described in
its MCP, Agent and Skill documentation. It is **configuration-tested**: the
entry follows the documented `mcp.servers` shape, and regression tests cover
existing servers, repeat connects, malformed configuration, the `.agents`
precedence rule, and previews. No live ZCode session has been exercised, so a
generated configuration is not evidence that the agent follows the Camp
workflow.

```sh
camp connect zcode --profile work            # user scope
camp connect zcode --profile work --project  # workspace scope
```

| | ZCode (`zcode`) |
|---|---|
| Scope | User: `mcp.servers` in `~/.zcode/cli/config.json`, managed block in `~/.zcode/AGENTS.md`, skill in `~/.zcode/skills/using-agent-camp/`. Workspace: `mcp.servers` in `<project>/.zcode/config.json`, managed block in the project root `AGENTS.md`, skill in `<project>/.zcode/skills/`. |
| Entry shape | `command` and `args`, following the documented stdio example; no transport `type` |
| After connect | Start a new ZCode task, or send `/reload` in an open task. ZCode reads `AGENTS.md` when a task starts. |
| Verify | Settings → MCP Servers lists `agent-camp` with a connection status. In a workspace, ZCode connects the server only after you click **Trust**; Camp grants no trust itself. |
| Refused input | A launcher path or profile name containing `$`: ZCode does not document `${...}` handling in MCP values. |
| `.agents/mcp.json` | ZCode ignores the `.agents/mcp.json` of a scope entirely once the `.zcode` configuration of that scope holds any MCP server. `connect` refuses before writes when adding Camp would hide such a file; merge it into the ZCode configuration first, then reconnect. |
| Disabled server | ZCode stores `"enabled": false` in the entry. `camp connect zcode` writes the entry again without that flag, so a Camp server you disabled in Settings is enabled again by a reconnect. |
| Limits | Workspace servers win over user servers with the same name. No custom home directory or Windows paths are documented for ZCode; the adapter uses the home directory. |

Remove the connection like the others: delete the `agent-camp` entry from
`mcp.servers`, the skill directory, and the managed block between the Camp
markers in `AGENTS.md`.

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
