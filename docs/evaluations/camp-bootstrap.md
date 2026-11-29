# Camp startup workflow validation

The integration delivers an instruction to consult Camp before meaningful new
work, including tasks without a project directory. This is the agreed Superpowers-style workflow, not an execution
lock or a guarantee of model compliance.

## Delivery support

| Client/install | Mechanism | Scope and limitations |
|---|---|---|
| Claude Code, default setup/connect | User SessionStart hook in `~/.claude/settings.json`, MCP in `~/.claude.json` | Startup, resume, clear, compact; works independently of the current directory. Absolute `CLAUDE_CONFIG_DIR` relocates MCP, settings and skill. |
| Codex, default setup/connect | Effective nonempty user AGENTS.override.md or AGENTS.md in `~/.codex`; MCP in `~/.codex/config.toml`; skill in `~/.agents/skills` | Global guidance; project overrides retain their precedence. Absolute `CODEX_HOME` relocates config and instructions, not user skills. |
| Cursor, default setup/connect | User `~/.cursor/hooks.json` sessionStart hook and an owned offline launcher script | New conversation context, not a blocking gate. User hooks are local; cloud agents do not load local home configuration. |
| Explicit `connect --project` | Local MCP/skill plus Claude hook, Codex instruction block, or Cursor always-applied rule | Optional directory-specific integration, not a prerequisite for using Camp. Does not remove user integration. |
| Claude Desktop / generic | Manual instructions | Automatic activation is not claimed. |
| Existing Claude plugin | Workflow skill | CLI connection installs startup delivery; plugin hook delivery remains pending. |

## Automated evidence

Tests exercise the offline JSON formatter, exact launcher argument delivery with
spaces/apostrophes/dollar signs/backticks, idempotent install, preservation of
unrelated settings and hooks, no-write previews of Camp-owned additions, Codex table updates,
malformed-file rejection before writes, override precedence and symlink safety.
Additional tests pin default user scope, no writes to an unrelated task directory,
custom client profiles, global hook preservation, Cursor hook execution from
another directory, and repair of executable permissions on its owned script.
The real Monty guide scenario exercises discovery, rules lookup, bounded reads,
outline, authorized outcome persistence, and idempotent retries.

Verified in this checkout:

- Full Go test suite with the repository Python/Monty runtime: PASS.
- Client Go race suite (`go test -race -count=1 ./camp-cli/...`): PASS for the user-scope correction. The earlier full-project race suite also passed before this correction.
- `go build ./...` and `go vet ./...`: PASS.
- Disposable local `camp setup` → `camp doctor --write` → `camp down`: PASS.
- Client/server production dependency boundaries: PASS.
- Fresh code review findings (preview credential disclosure, whitespace TOML
  duplicate tables, empty override shadowing) reproduced RED and fixed GREEN.

Installed clients report Claude Code 2.1.239 and Codex CLI 0.164.0. Actual client
instruction loading and model behavior have not been exercised; Cursor is
unavailable here. Claude uses the documented executable/args hook form. Older
client compatibility needs actual loading checks.

Codex edits refuse multiline TOML strings, quoted MCP table names, and
inline/array MCP configuration rather than guess. Apply the previewed Camp
stanza manually in those cases.

## Behavioral trials

Actual model compliance for new tasks, follow-up replies, ambiguous spaces,
unavailable service, compaction, and user opt-out has not been measured. No
percentage or universal client-loading claim follows from passing Go tests.

## References

- [Claude hooks](https://code.claude.com/docs/en/hooks)
- [Claude user MCP scope](https://code.claude.com/docs/en/mcp#user-scope)
- [Codex global instructions](https://developers.openai.com/codex/guides/agents-md)
- [Cursor user hooks](https://cursor.com/docs/hooks)
- [Cursor global MCP](https://cursor.com/docs/mcp#configuration-locations)
- [Codex skill locations](https://developers.openai.com/codex/skills)
- [Codex project configuration](https://developers.openai.com/codex/config-basic)
- [Cursor project rules](https://cursor.com/docs/rules)

## User-scope correction

The user clarified that Camp is a general working environment, not necessarily a
coding project. Default setup/connect now install user-wide startup delivery;
`--project` is optional. A disposable local Claude Code configuration probe
confirmed that user MCP config moves to `CLAUDE_CONFIG_DIR/.claude.json` when the
variable is set. No real user configuration was modified by the probe or tests.

The existing project-level regression tests explicitly select project scope.
The setup regression runs from an unrelated plain directory and asserts it stays
empty while global MCP and startup hooks are installed in a temporary user home.

Latest correction verification: full Go tests with real Monty, build, vet and
client race tests passed. A disposable `setup --clients claude-code,codex,cursor`
followed by `doctor --write` passed. From a plain task directory, all three CLI
previews stayed user-scoped; installed Claude Code `mcp get` and Codex `mcp list`
read the global connection, and the generated Cursor hook emitted valid startup
context. The task directory stayed empty. The server was stopped after the run.
These checks confirm config parsing and hook execution, not LLM compliance.

Fresh review found an additional Codex merge case: inline/dotted server entries
under `[mcp_servers]` could be duplicated into invalid TOML. Three regression
forms failed before the fix; unsupported representations are now refused before
any writes, with instructions to merge manually.

## Additional harnesses (2026-11-29)

The `hermes`, `gemini`, `opencode`, and `opencode-v2` adapters use the same
private bridge profile, workflow skill, managed instructions and offline preview
contract as existing adapters. Hermes requires an initialized profile and rejects
project scope. The two OpenCode keys deliberately select incompatible schemas.

Native probes used disposable home/configuration directories under `/tmp`, a
freshly built Camp CLI, Node 24.15.0, Gemini CLI npm package 0.71.1 and OpenCode
npm package 1.19.6. No real user configuration or model credentials were changed.

- `gemini --version`: 0.71.1. `gemini skills list` discovered and enabled
  `using-agent-camp` at the generated user skill path. `gemini mcp list` parsed
  the exact Camp launcher and bridge arguments. The untrusted probe directory
  suppressed MCP execution, as expected; this is parser evidence, not a live
  Camp connection or model behavior check.
- `opencode --version`: 1.19.6. `opencode debug config` read the generated V1
  MCP command array. `opencode debug skill` returned the `using-agent-camp` entry with the
  generated skill path. Startup instructions were verified against the pinned
  loader source; no model session was used to measure compliance.
- Installed Hermes source-runtime functions `load_config_readonly`,
  `load_soul_md`, and `find_all_skills` loaded the generated MCP entry, retained
  the probe identity plus Camp bootstrap, and found `using-agent-camp`.
  Python distribution metadata reports 0.0.0, so no release-version compatibility
  is inferred from this probe. v0.23.5 was the documentation research baseline.
- OpenCode V2 is covered by schema/configuration fixtures only. No pinned V2
  binary was executed. Do not infer a minimum or all-future-versions guarantee.

Regression coverage includes idempotent installs, foreign settings/comments,
YAML/JSONC ambiguity rejection, custom Gemini home/context, inherited context
filename in project scope, system policy rejection, literal interpolation
hazards, effective OpenCode fallback instructions, preview privacy/no writes,
multiple OpenCode config rejection, unsupported Hermes scope/identity and symlink
preflight. Actual model compliance remains unmeasured.

Final verification for this change: `go build ./...`, `go test -count=1 ./...`
with `CAMP_TEST_PYTHON=runner/.venv/bin/python`, client `go test -race -count=1
./camp-cli/...`, `go vet ./...`, and dependency-boundary checks passed. A fresh
review and scoped re-reviews found no remaining actionable findings after the
context-preservation and policy fixes. Native V2 and model compliance remain
unverified as stated above.
