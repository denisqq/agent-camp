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
| ZCode (Z.ai) | `zcode` | Experimental, Desktop 4.2.1, user only |
| Cline | `cline` | User only (Cline documents no project MCP configuration) |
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
the client documents a disabled flag (ZCode `enabled`, OpenCode `enabled`/`disabled`, Codex
`enabled = false`); the result says so and how to enable it again. The result
text also names the profile a replaced entry pointed at and whether the
launcher path moved.

Camp checks the skill file separately. To update an earlier `SKILL.md`, it
looks for `name: using-agent-camp` in the YAML frontmatter and the original
Camp heading at the start of the body. If you have your own skill at that
path, move it to a different directory before reconnecting.

## ZCode (Z.ai)

The experimental `zcode` adapter targets **ZCode Desktop 4.2.1** with the
built-in ZCode Agent, local projects and the default data directory on Linux
x64 and Apple Silicon macOS. Select it explicitly during setup or use a saved
profile. The standalone CLI, remote projects and custom data roots are outside
this scope. Live verification is still pending.

```sh
camp connect zcode --profile work --print
camp connect zcode --profile work
```

Preview validates the inputs and shows Camp's additions offline. Installation
is user-wide. Camp refuses `--project` before connecting or writing files.

| File | Camp's changes |
|---|---|
| `~/.zcode/cli/config.json` | Adds `mcp.servers.agent-camp` with the absolute launcher in `command` and `["bridge", "--profile", "work"]` in `args`. Use `--name` for another server name. |
| `~/.zcode/AGENTS.md` | Updates the managed block, leaving your other instructions in place. |
| `~/.zcode/skills/using-agent-camp/SKILL.md` | Installs the workflow skill. |

Camp leaves credentials in the private profile store. It grants no trust or
permissions. In **Settings → MCP Servers** refresh the list and check the
selected server. In **Settings → Skills** refresh and check whether
`using-agent-camp` is enabled. Start a new task. In an open task,
[`/reload`](https://zcode.z.ai/en/docs/commands) interrupts current work and
keeps history. To verify the connection, have the agent read an authorized
Camp document and compare the answer with its contents. Generated files do
not verify a live connection.

### If the connection needs attention

- Under [ZCode's precedence rules](https://zcode.z.ai/en/docs/mcp-services),
  the first native server in a scope hides that scope's entire
  `.agents/mcp.json`. If Camp refuses to hide user servers, merge the entries
  you need from `~/.agents/mcp.json` into `mcp.servers` in the user config first.
- A project server with the same name takes precedence. Camp checks only the
  current directory for `.zcode/config.json` and, if it lists no servers,
  `.agents/mcp.json`. Run preview in the project root and choose a distinct
  `--name` if needed. Project files stay untouched.
- Fix malformed or duplicate JSON keys and unsafe file paths before retrying.
  Use an absolute launcher and avoid `$` in its path or the profile name.
  Resolve foreign server or skill collisions as described above.
- Reconnect preserves and reports `"enabled": false` on an owned server. To
  re-enable it, remove that key from the Camp entry and reconnect. Check the
  skill's own enabled state separately.

To uninstall, remove only the confirmed Camp server entry, the block between
the two Camp markers (including the markers) and the Camp-owned skill file.
Keep other servers, instructions and skills.

## Cline

The `cline` adapter targets Cline as described in its Config, MCP, Rules and
Skills documentation. The same `~/.cline/` directory serves the IDE extension,
the `cline` CLI and the SDK. It is **configuration-tested**: the entry follows
the documented `mcpServers` shape, and regression tests cover existing servers,
repeat connects, directory overrides, malformed configuration, unowned rule
files and previews. No live Cline session has been exercised, so a generated
configuration is not evidence that the agent follows the Camp workflow.

```sh
camp connect cline --profile work
```

| | Cline (`cline`) |
|---|---|
| Scope | User only: `mcpServers` entry in `~/.cline/data/settings/cline_mcp_settings.json`, managed block in `~/.cline/rules/agent-camp.md`, skill in `~/.cline/skills/using-agent-camp/`. An absolute `CLINE_DIR` replaces `~/.cline/`; an absolute `CLINE_DATA_DIR` replaces `~/.cline/data/` for the MCP file. |
| Entry shape | `command` and `args`, following the documented stdio example; no transport `type` and no `alwaysAllow`, so Cline keeps asking before each Camp tool call. |
| After connect | Restart Cline: reload the IDE window or start a new `cline` CLI session so it reads `cline_mcp_settings.json`. |
| Verify | In the IDE: MCP Servers lists `agent-camp` with its tools. Ask for the Camp rules of a space the device may read and confirm a Camp tool call appears and needs your approval. |
| Refused input | `--project`: Cline's project `.cline/` directory carries rules, skills and hooks but no MCP servers, so there is nothing to connect. A launcher path or profile name containing `$`: Cline does not document `${...}` handling in MCP values. A non-empty `~/.cline/rules/agent-camp.md` without Camp markers: that file is yours, and Camp leaves it untouched. |
| Disabled server | Cline stores `"disabled": true` in the entry. `camp connect cline` writes the entry again without that flag, so a Camp server you disabled in the MCP panel is enabled again by a reconnect. |
| Limits | Global rules in `~/Documents/Cline/Rules` and project rules in `.clinerules/` or `AGENTS.md` are not used by the adapter; Camp writes only its own file under `~/.cline/rules/`. Windows paths were not exercised. |

Remove the connection like the others: delete the `agent-camp` entry from
`mcpServers`, the `using-agent-camp` skill directory, and `~/.cline/rules/agent-camp.md`
(it contains only the managed block). Other rules and servers stay as they were.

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
