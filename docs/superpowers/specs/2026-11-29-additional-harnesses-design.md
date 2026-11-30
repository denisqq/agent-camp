# Full integrations for additional agent harnesses

Status: design and both parser dependencies approved by the user.

## Intent

Extend `camp connect` and `camp setup --clients` with `hermes`, `gemini`, and
`opencode`. The user selected the same full integration as Codex/Claude Code:
MCP connection, workflow skill, and instructions loaded into the agent's context.
Add the supported harnesses and version evidence to README.

## Approaches

1. Full adapters using each harness's native configuration, skills, and startup
   context. Selected by the user: preserves the existing Camp onboarding workflow.
2. MCP-only entries. Rejected: exposing tools does not deliver the Camp workflow.

## Shared contract

- Reuse the private Camp profile and `camp bridge --profile NAME`; never copy
  credentials into harness configuration.
- Default to user/profile scope, independently of the current project.
- Preserve unrelated configuration, instructions, and MCP servers. Reinstall
  updates only Camp-owned entries and managed instruction blocks.
- Retain preflight validation, backups, symlink checks, concurrent-edit checks,
  and `--print` previews containing only Camp additions. No harness or model is
  launched by preview.
- Report `pending-reload`, exact files, delivery mode, and applicable limitations.
  Installation is not evidence that a model obeyed the instructions.
- Centralize client names used by setup validation, connect help, and completion.
- No changes to the engine, storage format, authorization, or run semantics.

## Native adapters

### Hermes Agent (NousResearch)

- Select the default `~/.hermes` or explicit absolute `HERMES_HOME` profile.
- Merge the named command/args entry under `config.yaml:mcp_servers`.
- Install `skills/using-agent-camp/SKILL.md` in that profile.
- Deliver the managed bootstrap in profile-wide context, not a cwd-only AGENTS.md.
  `SOUL.md` is the verified global context file; retain all existing user text.
  Before creating a previously absent SOUL.md, verify the pinned release's default
  identity behavior and preserve it rather than replacing it with Camp rules.
- Reject `--project` before writes unless the pinned Hermes release supports
  genuinely project-local MCP plus context. Never silently perform a global
  installation when project scope was requested.
- Do not change active profiles, tool permissions, or third-party server entries.

### Gemini CLI

- User MCP configuration: `~/.gemini/settings.json:mcpServers`.
- User skill: `~/.gemini/skills/using-agent-camp/SKILL.md`.
- User startup instructions: a managed block in the effective global context
  file (normally `~/.gemini/GEMINI.md`). Respect configured context filenames;
  reject an unsupported override before writing instead of installing inert text.
- Project scope uses `.gemini/settings.json`, `.gemini/skills`, and the effective
  project context file. Preserve normal workspace trust and permission behavior.

### OpenCode

- Respect its documented global configuration directory and project locations.
- Merge the local MCP server with `command: [launcher, "bridge", "--profile", name]`.
- Install the workflow skill in the native skills directory and a managed
  bootstrap in the effective global/project instruction file.
- V1 uses `mcp.NAME`; V2 uses `mcp.servers.NAME`. Explicitly select the compatible
  schema from verified version/configuration evidence; reject ambiguity rather
  than write both schemas. Do not migrate unrelated settings.
- Handle existing JSONC files, including comments and trailing commas. Do not
  create a lower-priority JSON file that the existing configuration shadows.

## Configuration parsers (proposed dependencies)

Use a maintained YAML v3 node parser for Hermes and `github.com/tailscale/hujson`
for JSONC edits. Preserve unrelated values and comments; whitespace formatting
may change. Validate duplicate keys and unexpected types before any writes.
These are compiled Go dependencies, not separate installed executables. Exact
module versions will be pinned and reviewed before adding them. Repository policy
requires user approval of new runtime dependencies.

## Version support and README

README gets a table covering Codex, Claude Code, Cursor, Hermes, Gemini CLI,
OpenCode, and the existing manual Claude Desktop/generic integrations. Columns:
CLI key, integration level, supported/tested version, scope, and limitations.

Record exact versions and evidence in `docs/evaluations/camp-bootstrap.md`:
configuration tests, actual client parsing/context loading, and model compliance
are different levels. Do not claim an untested minimum version or an open-ended
`>=` range. Unverified versions are explicitly labeled.

Research baselines on 2026-11-29: Hermes v0.23.5, Gemini CLI v0.71.1, and OpenCode
v1.19.6 stable plus separately documented V2. These are candidate validation
targets, not compatibility claims. Existing evidence records Claude Code 2.1.239
and Codex CLI 0.164.0; Cursor has no recorded live version check.

## Validation

- Native config parsing, skill discovery and bootstrap delivery for each pinned
  harness, in disposable profiles. Do not mutate the user's actual agent setup.
- Reinstall, foreign-server/settings preservation, custom profile locations,
  malformed config, comments, duplicate keys, instruction overrides, paths with
  shell metacharacters, preview privacy/no writes, and symlink rejection.
- Setup/connect routing and unsupported project-scope rejection before writes.
- Existing adapters remain covered. Run build, full Go tests, client race tests,
  vet, and the existing client/server dependency-boundary check.
- Distinguish unavailable live harness checks from passing fixture tests in the
  final report and support matrix.

## Sources

- https://github.com/NousResearch/hermes-agent/blob/main/website/docs/user-guide/features/mcp.md
- https://github.com/NousResearch/hermes-agent/blob/main/website/docs/user-guide/features/skills.md
- https://github.com/NousResearch/hermes-agent/blob/main/agent/prompt_builder.py
- https://github.com/NousResearch/hermes-agent/releases/tag/v0.23.5
- https://geminicli.com/docs/tools/mcp-server/
- https://geminicli.com/docs/cli/skills/
- https://github.com/google-gemini/gemini-cli/releases/tag/v0.71.1
- https://opencode.ai/docs/mcp-servers/
- https://opencode.ai/docs/skills/
- https://github.com/anomalyco/opencode/releases/tag/v1.19.6
