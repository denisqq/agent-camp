# Camp startup workflow validation

## Public connection validation (2026-12-01)

`scripts/smoke-connections.py` verifies closed-server invitations and open public
connections using temporary server/device homes and real binaries. The public
device supplies only the server URL: no invitation, stdin input or saved profile.
It receives a separate user and device identity, installs Codex and Hermes with
their skills, preserves Hermes identity text, and performs a real SDK write/read
and MCP discovery. Reconnect preserves the profile and creates no local server
configuration or runtime. Closing public admission preserves already-issued
access. The combined smoke passed, together with the full Go test suite using
the repository Monty runtime, build and vet.

The production host was checked separately: both installed harness bridge
commands initialized and returned the workspace map, global startup instructions
were present, systemd was active, and public HTTPS readiness succeeded. Production
remains v0.3.0 with public registration disabled; the unified connection build
must be released and deployed before advertising the new one-command flow there.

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
| ZCode Desktop | User only. `mcp.servers` in `~/.zcode/cli/config.json`, managed block in `~/.zcode/AGENTS.md`, skill under `~/.zcode/skills/` | Configuration tests only. Reads the current project's settings to warn about name conflicts. Refuses project installs. |
| Windsurf editor | User scope, Cascade, global rules and skill. | Experimental. Live verification pending. |
| Cline | `mcpServers` entry in `~/.cline/data/settings/cline_mcp_settings.json`, managed block in `~/.cline/rules/agent-camp.md`, skill in `~/.cline/skills/` | Configuration tests only. User scope only (`--project` refused); no `alwaysAllow`; unowned rule file and `$` refused; invalid JSON refused untouched. |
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

## Unified device connection (2026-11-30)

Local setup and remote connect now share `installer/connection` for verified
profiles, durable pending claims and credential persistence, plus one CLI batch
installer for all selected harnesses. The first invitation policy admits another
device of `user-owner` into the configured starter workspace while public
registration remains disabled. Existing profiles and the legacy registration
endpoint remain compatible; new-device onboarding requires an upgraded server.

Contract tests cover invitation reserve/finalize on SQLite and PostgreSQL,
same-claim concurrent requests, exact retries after lost responses and profile
write failures, revoked/expired invitations, disabled users, changed issuer
scope/workspace, policy disable during grant, principal collisions, legacy pending
registration isolation, safe legacy profile names, path-escaping server responses,
redirect refusal and offline preview. SQLite import tests cover pending/completed
claims and schemas predating invitation tables.

Fresh review identified four Important defects and two lower-priority CLI issues.
Issuer narrowing, final admission checks, legacy agent adoption and profile-name
compatibility were fixed with tests observed failing before each fix. Invalid
agent labels were regraded Important because they could strand setup retries and
were fixed before pending-state persistence. One minor remains: simultaneously
providing deprecated `--url` and `--server` with equivalent URLs differing only
by trailing slash is rejected; either single flag works.

The disposable `scripts/smoke-connections.py` passed on rebuilt binaries: local
setup twice, closed-server invitation, an isolated laptop with Codex/Hermes,
reconnection preserving identity, a real SDK write/read, and stdio MCP
initialize/tools/map. Neither the production instance nor real user harness
settings were modified. The native Linux npm candidate smoke and container
replacement smoke also passed. The runner pack was reused from v0.3.0 because
this feature changes no runner callbacks/dependencies. No new release was
published by these checks.

Final verification: `go build ./...`, full `go test -count=1 ./...` and
`go test -race -count=1 ./...` with real Monty and disposable PostgreSQL,
`go vet ./...`, 11 npm launcher tests, dependency-boundary checks and
`git diff --check` passed. The final shared URL-helper delegation was also
verified with build/vet and installer/CLI race suites. Cross-platform install
matrix checks remain the CI gate when this branch is published for review.

## Ownership, reconnect and disabled state (2026-12-28)

Scope: the shared layer of PR #18 (`codex/product-polish`, base `0443593`), per the
approved H00 design (sections 7.1–7.4). Client-specific coverage (ZCode's nested
merge, the Kiro, Cline and Kilo flags) stays in its own PRs.

**Reconnect (7.1).** `nativeJSON` parsed the installer's "before" buffer with
hujson, and hujson rewrote that buffer in place when the value was patched or
formatted, so `applyInstall` no longer recognized the file it had read: a
reconnect that should have replaced Camp's own entry failed with `changed
during installation; rerun`, and rerunning failed the same way (Gemini CLI,
OpenCode v1 and v2; the Hermes YAML path was not affected). The merge now
parses a private copy. Tests: `TestNativeMergeLeavesCallerBufferUntouched`,
`TestNativeReconnectReplacesExistingEntry` (both watched RED, then GREEN).

**Ownership (7.2).** An entry under Camp's name is replaced only when it has
Camp's key shape, Camp's bridge arguments, and a command proven to be a Camp
launcher — always evaluated on the **existing** entry's command: the launcher
of the profile being installed (P1), the launcher recorded in any saved Camp
profile (P2, read from `profiles.Store` metadata only — `CredentialRef` is a
reference id and no credential is read), or a regular file with the same
contents as the current launcher (P3). A path proof (P1/P2) accepts a regular
file or a path that does not exist yet — an old launcher that is gone still
proves its recorded path — and refuses an existing directory, symlink or device
and any path that cannot be resolved. P3 hashes only opened regular
descriptors with SHA-256: `Lstat` must report a regular file, the descriptor is
opened non-blocking and must be the checked file (`os.SameFile`), at most
64 MiB are streamed from each side, and nothing is executed; distinct paths
with equal bytes are accepted, a different program, a symlink, a directory, a
file past the cap or a file swapped between check and open prove nothing
(`TestPathProofRefusesNonRegularAndUnresolved`, `TestContentProofIsBoundedAndRegular`,
`TestContentProofFailsClosedOnSwappedFile`). An older Camp key shape widens only the
shape check (P4), never the proof. A foreign program with bridge-like
arguments, an unregistered old path, a symlink or a directory as the command,
a Camp launcher with other arguments, and the plugin's HTTP entry are refused
before any write. The check covers the generic JSON path (Claude Code,
Cursor), Codex TOML (whose `command` was previously unchecked; its existing
guards stay), the native JSON-Patch path (Gemini, OpenCode v1/v2) and Hermes
YAML. The reconnect result reports what changed: `Replaced the Camp entry that
pointed at profile "…"`, `Updated the launcher path`. An entry that carries Camp's shape and bridge arguments but an unproven
command — typically Camp's own earlier launcher after the npm-installed CLI
moved to a new version directory — is refused with a message that names it as
Camp's earlier entry and its command (`TestUnprovenCampShapedEntryNamesTheCommand`).
That is the "moved and upgraded launcher with an unknown old path" case of spec
7.2: a verified safe refusal — nothing is written, nothing is guessed, the
profile schema is not extended here, and no live behavior is claimed for it
(the live upgrade check P-h of H00 remains NOT TESTED). A Codex table without
`command` or without `args` is refused as foreign. Tests: `TestOwnershipMatrix`
(7 paths × 10 cases), `TestForeignServerEntryIsLeftUntouched`,
`TestForeignCodexTableIsLeftUntouched`, `TestForeignSkillFileIsLeftUntouched`,
`TestOwnedEntryDoesNotOwnTheSkillFile`, `TestRegisteredLaunchersDoNotReadCredentials`.
Skill-file ownership stays a separate predicate (`campOwnedSkill`).

**Regression checks after review (2026-12-30).** With a single saved profile,
`TestConnectUpgradesOnlyRegisteredLauncher` verifies that updating the profile
during a reconnect preserves the previous launcher's registration until the
client configuration is updated. The test uses a local test server.
`TestInstallPreservesUserSkillMentioningCamp` covers an empty file, a quoted
example, a different heading and ambiguous YAML names. Refusal leaves the
skill untouched and creates no backup, MCP configuration or hook. Codex
tests cover fractions, exponents, digit separators and refusal of malformed
numbers before installation.

**Disabled state (7.3).** A documented disabled flag on Camp's own entry is kept
across a reconnect and reported with an enable hint. Documented, per path,
from sources opened on 2026-12-28: OpenCode v1 `enabled: false` (upstream tag
`v1`, `packages/web/src/content/docs/mcp-servers.mdx`: "You can also disable a
server by setting `enabled` to `false`"); OpenCode v2 `disabled: true`
(opencode.ai/docs/mcp-servers: "Use `disabled`, not an `enabled` field");
Codex `enabled = false` (developers.openai.com/codex/config-reference:
`mcp_servers.<id>.enabled`, "Disable an MCP server without removing its
configuration"). No flag is documented in the sources read for Claude Code,
Cursor, Gemini CLI (the `gemini mcp disable` command exists; the stored key
was not shown) or Hermes, so nothing is preserved there and such a key is
foreign. Any other value of a flag (`disabled: false`, `enabled = true`,
`enabled = "false"`, a v2-only flag on a v1 entry) is foreign: refused with the
file untouched. The enable hint recommends only what a reconnect accepts —
removing the flag key, never flipping the boolean (a flipped value would be
refused as foreign); following it enables the server on the next connect while
foreign servers and settings in the same file survive both steps
(`TestEnableHintRecommendsOnlyRemoval`, `TestDisabledRecoveryAfterRemovingTheKey`).
Tests: `TestReconnectKeepsDocumentedDisabledFlag`,
`TestSurplusDisabledFieldsAreForeign`.

**Defensive invariants after the third independent review (R8/R9/R13).**
*One interpreted path.* A path proof (P1/P2) canonicalizes both paths before
it compares them: every existing component is resolved, the final component is
left unresolved so a symlink there is still seen, and the stat check runs on
the canonical form — the comparison and the stat always refer to the same
file. A `.` or `..` component is refused for every proof (Camp writes plain
absolute paths; Clean would collapse such components differently from the OS:
`link/../camp` through a symlinked directory is not the launcher Clean says it
is). The absent registered launcher keeps its recorded path; an unresolvable
component proves nothing (`TestPathProofUsesOneInterpretedPath`). *Codex TOML
is parsed, not trimmed.* Values are read as TOML strings — basic strings with
escapes and literal strings — after an inline comment outside quotes is
removed; a `#` inside a string stays part of the value; a preserved
`enabled = false` line keeps the user's comment; a same-name table that is
empty at EOF, holds only a comment, or carries an unterminated string is
refused, never reported as replaced (`TestCodexTomlSyntaxIsParsedNotTrimmed`).
*Generic JSON.* Duplicate keys anywhere in the file are refused before the
ownership check, because a collapsed duplicate could let Camp and the client
read different entries (`TestGenericJSONRefusesDuplicateKeys`). *Hermes YAML.*
Field values must be strings where the shape requires them: an integer,
boolean, timestamp or custom-tagged scalar, a custom-tagged mapping or a
non-string key is not Camp's entry (`TestHermesYAMLRejectsNonStringFields`).

**Fourth review: trailing separators, strict Codex tables, typed Hermes
fixtures.** A path that ends in a separator (`/`, and both separators on
Windows) names a directory and is never canonicalized into a launcher; empty
path components are refused the same way; the absent registered launcher keeps
its recorded path (`TestPathProofRejectsTrailingSeparatorAndEmptyComponents`).
A Codex table is touched only when Camp can parse all of it: a present but
unproven `command` — an empty value included — is not ownership, a duplicate
key in the table or trailing text after a header is refused, a comment on the
Camp table's header travels with the rewritten header, and a string left open
at the end of any line in `config.toml` is refused before any write
(`TestCodexTomlStrictValidation`). No TOML parser is declared in `go.mod` and
none was added. After the fifth review, every line outside Camp's table must
be *confirmed* single-line TOML before Camp writes at all
(`toml_lines.go`): blank lines, comments, table and array headers, and
`key = value` lines whose value is a string, number, boolean, date-time,
array or inline table that closes on the same line. A key without a value, a
bare word, an unclosed array or inline table, or a multi-line value is not
confirmed and the file is left untouched — including valid TOML that spans
lines, which Camp cannot parse without a dependency. A sibling table after
Camp's table is no longer mistaken for Camp's extra settings; only a real
child table (`mcp_servers.agent-camp.env`) is refused as such
(`TestCodexForeignTOMLGate`). **Decision needed:** either accept the
fail-closed refusal of valid multi-line values in `config.toml`, or approve a
strict TOML parser as a validation-only dependency.
The Hermes type tests name the proven synthetic launcher, so a refusal can come
only from the field type, tag or key type, never from an unprovable command
(`TestHermesYAMLRejectsNonStringFields`).

**Verification (export of `0443593` plus these changes).** `go build ./...` 0;
`go vet ./...` 0; `go test -count=1 ./...` with the real Monty runner 0 (21
packages ok); `go test -race -count=1 ./camp-cli/...` 0; `git diff --check` 0.

**Compatibility with the client PRs (spec 10.2, no merge).** In a clean export
of `0443593` per adapter head: this change applies cleanly; the Copilot delta
(#19) applies textually but its tests do not compile beside this change
(`assertNoWrites`, `writeFile` and `campEntry` are declared twice — #19 carries
copies of helpers #18 already has); the Windsurf (#20), Freehand (#21), ZCode
(#22), Cline (#23) and Kiro (#24) deltas conflict textually in
`camp-cli/clients/bootstrap.go`. Each client PR is therefore **BLOCKED on #18**
until it applies the shared predicate and drops its duplicate helpers; the
conflicts are recorded as files and hunks, not resolved here.

Not claimed: any live client behavior. These are deterministic configuration
tests only; transport and live agent verification remain NOT TESTED (H00 8.5).

## ZCode Desktop 4.2.1 (2026-12-30)

Experimental, built-in ZCode Agent, local project, default user data directory.
The [release history](https://zcode.z.ai/en/changelog) identifies the design
target. The rolling references for [MCP configuration](https://zcode.z.ai/en/docs/mcp-services),
[startup instructions](https://zcode.z.ai/en/docs/agents),
[skills](https://zcode.z.ai/en/docs/skill) and
[reload](https://zcode.z.ai/en/docs/commands) were checked on 2026-12-30.
These references do not establish runtime behavior on either platform.

| Platform | Docs reviewed | Configuration generated | Transport | Live agent |
|---|---|---|---|---|
| Linux x64 | Yes | Passed locally, synthetic homes | Untested | Untested |
| macOS Apple Silicon | Yes | Pending independent run | Untested | Untested |

### Deterministic checks

On Linux with Go 1.27.3, the CLI was exercised with separate temporary homes,
private stores, project directories and a local HTTP fixture. The old branch
at `d8263df` accepted project installs, replaced foreign entries and removed
a user's disabled flag. After integrating the ownership layer from `eba0bd7`,
the corrected adapter passed 28 pairs of preview and install checks. All
18 expected refusals left the file tree intact and made zero HTTP requests.
The other cases covered initial setup, stable reconnect, private preview,
disabled state across profile changes, same-name project warnings, existing
shared servers and exact preservation of large integers. These are fixture
outcomes. They do not measure user success.

The 28 pairs above were a separate CLI exercise. For the committed Go regressions run
`go test -count=1 -run 'ZCode|OwnershipMatrix|Disabled|EnableHint|UnprovenCamp' ./camp-cli/...`.
Include both client orders with `--project` and duplicate fallback keys, an
unrelated launcher with bridge arguments, unsafe backup paths and an
unowned skill. Check recovery after removing the cause of refusal.

### Pending live verification

Use a synthetic Camp and a clean Desktop profile on each OS. Record version,
model, permissions and one-time trust steps. Verify an actual tool call. Give
the agent an ordinary task without naming Camp. Require unprompted discovery,
use of rule A and an authorized result with a recorded path and revision.
Confirm that an unauthorized read and write both fail without disclosure or
mutation. Change A to B in a separate session. A fresh task must reuse the
prior record and apply B without coaching. Repeat after reconnect, full
restart and a supported upgrade. Exercise disabled and foreign-entry recovery.
Report correct results per attempt, time to the first correct result, manual
interventions, approvals and failures. Repeated help fails the autonomy check.

## Windsurf editor with Cascade (2026-12-30)

Experimental target from the [stable changelog](https://docs.devin.ai/desktop/changelog)
reviewed on 2026-12-29, v1.9577.24 on Linux x86-64, user scope.
The [adapter guide](../CLIENTS.md#windsurf-editor) maps all three files and
the global rule limit to the unversioned editor documentation.

Run `go test -count=1 -v -run 'Windsurf|OwnershipMatrix' ./camp-cli/...`.
With temporary homes and a loopback identity fixture, both client orders,
two server names and preview/install gave 56 refusals before HTTP or file
changes and eight successful controls. On the original adapter, 32 of those
refusals were missed. Reconnect fixtures cover the three launcher proofs,
an empty and a populated tool list, comments, large integers, and unchanged
file timestamps. The merged rule boundary was 6,000 vs 6,001 code points.

In a pseudo-terminal, `setup --interactive --service=false` and
`client setup --interactive` each wrote all three files on explicit selection
and none when skipped. A stub editor on PATH was never called. Only the CLI
contacted the loopback fixture.

Still open on a clean editor profile with an isolated Camp server:

- After Refresh MCP, record the client-issued tool calls, editor version, OS,
  model, time and interventions. Check autonomous discovery, use of rule A,
  an authorized write and denied reads and writes.
- Change only the Camp rule to B. Start a fresh conversation and verify reuse
  of the written result and application of B without hints.
- Check reconnect, full restart, supported upgrade, disabling, collision
  refusal and recovery. Server visibility alone cannot establish task success.

## Cline VS Code extension 4.1.25 (2026-12-30)

Experimental, user scope. [Client guide](../CLIENTS.md#cline-for-vs-code).
Sources reviewed for [4.1.25](https://github.com/cline/cline/releases/tag/v4.1.25)
on 2026-12-30. The [extension schema](https://github.com/cline/cline/blob/01b8a9724da905423e636396d7fb4acdf47796bb/apps/vscode/src/services/mcp/schemas.ts#L91-L137)
selects stdio for a command without a type. The SSE default in the
[general guidance](https://docs.cline.bot/mcp/mcp-overview) applies to URL
entries. Camp writes only command and bridge arguments on creation.

| Platform | Source review | Configuration | Extension transport | Live task |
| --- | --- | --- | --- | --- |
| Linux x64 | 4.1.25 | Synthetic profiles | Unverified | Unverified |
| macOS | 4.1.25 | Pending platform run | Unverified | Unverified |

The [rule search](https://github.com/cline/cline/blob/01b8a9724da905423e636396d7fb4acdf47796bb/sdk/packages/shared/src/storage/paths.ts#L567-L583)
includes both the Cline home and Documents. Compare the
[extension skill scan](https://github.com/cline/cline/blob/01b8a9724da905423e636396d7fb4acdf47796bb/apps/vscode/src/core/storage/skill-directories.ts#L16-L40)
with the [SDK paths](https://github.com/cline/cline/blob/01b8a9724da905423e636396d7fb4acdf47796bb/sdk/packages/shared/src/storage/paths.ts#L511-L522)
when testing relocated roots. The [skill toggle](https://github.com/cline/cline/blob/01b8a9724da905423e636396d7fb4acdf47796bb/apps/vscode/src/core/controller/file/toggleSkill.ts#L36-L49)
can change the skill header independently of server settings.

Run `go test -count=1 -run 'Cline|OwnershipMatrix|DisabledRecovery' ./camp-cli/...`.
Check both client orders, preview privacy, mismatched paths, server and
skill ownership, disabled recovery and wizard selection. Confirm the
intended tests actually ran.

For each platform and root layout, start with an isolated profile. Record
version, model, approval settings, elapsed time, assistance and tool calls.
Give a fresh task without naming Camp. Require discovery, use of rule A,
an authorized write and its path and revision. Verify denied reads and
writes separately without disclosure or mutation. Change only the rule
to B and start a fresh task. Require the exact prior result and rule B.
Repeat after reconnect, full restart and upgrade. Test recovery from a
disabled entry and a foreign collision. Record failures and interventions.
