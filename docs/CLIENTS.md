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
