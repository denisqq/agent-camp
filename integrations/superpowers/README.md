# Camp integration for Superpowers

This bundle adds an opt-in workspace provider to the native Superpowers startup,
skills and execution helpers. Camp remains a document workspace. Git owns the
original code/design/plans; existing Superpowers ledgers retain exact checkpoints
until Camp confirms their save. There is no Outbox or background delivery service.

The source patches target Superpowers 7.0.2 at
`22f0b463e7a5e579904dd6211a520321035526f7`. They are local integration artifacts,
not an upstream release or a replacement for the installed plugin. Do not apply
them to a plugin cache: use a separate source checkout and the harness's supported
local-plugin/skill path. Claude live behavior and full cross-harness continuation still need validation;
one basic Codex read/write smoke passed.

## Verify the bundle

From the Camp checkout, with a matching Go toolchain:

```sh
CAMP_GO=/absolute/path/to/go ./integrations/superpowers/verify-patches.sh /path/to/superpowers
```

This applies the series in order in a temporary copy and runs bootstrap, helper,
SDD and artifact contracts plus upstream hook tests. The original source checkout
and installed plugins are unchanged. Test logs may include expected offline warnings.

## Install with the Camp wizard

`camp setup` now offers Superpowers as an optional installation step. It downloads
and verifies the exact source archive, applies the embedded patches in a managed
private directory, and previews native client changes. Codex receives a native
skills symlink; Claude receives a local-directory marketplace. Existing sources
are preserved; enabled user-level Claude Superpowers entries are switched off
when the managed source is selected. An unmanaged real skills directory conflicts.
The summary shows the pinned v7.0.2 source and affected paths before applying.

With one saved Camp connection and Codex or Claude Code detected, bare interactive
`camp setup` offers **Connect Superpowers to Camp** first. Review the
detected clients and source switches, then confirm. This installs for the user
from any directory. In a new session the agent discovers spaces via Camp MCP
and selects one using the task context. At first save the agent proposes a destination for the current design or plan.
The saved choice follows its progress ledger, including design-to-plan inheritance.
Different plans in one folder may select different spaces or branches. A folder
binding is an optional default.
Use the full setup menu to select different clients.

The wizard can bind the current folder to an explicitly selected accessible space.
For automation:

```sh
camp setup --non-interactive --server https://camp.example.com \
  --clients codex,claude-code --integrations superpowers --bind SPACE --json
```

For a first connection to an invitation-only server, add `--invite-stdin`
and pipe the code from your secret manager. With `--non-interactive`, setup
leaves stdin untouched and reports a missing invitation unless you explicitly
request that input. Keep the code out of command arguments.

This configures source/MCP entries; reload clients and verify activation. A separate
Superpowers plugin enabled through an app or project scope may still need to be
disabled in that scope. The installer does not change installed plugin caches or
project plugin settings. Live Claude/Codex behavioral limits below still apply.

## Configure a workspace

Build Camp, create/use an authorized private profile, and install Camp MCP for your
harness with the existing `camp connect` workflow. Set the profile's absolute
launcher to the Camp CLI being used. Discover spaces, then explicitly select a
space and existing branch document. Before writing, the agent reads applicable
Camp guidance in a separate read-only run.

```sh
camp workspace map --profile NAME --json
camp workspace configure --repo /path/to/worktree --profile NAME \
  --space SPACE --root-id DOCUMENT_ID --root-path /chosen-branch \
  --server-id local-server-id --repo-id unique-worktree-id --json
# Repeat with --apply after reviewing the preview.
```

For the entire space use `--root-path /` and omit `--root-id`: the space root is
not a document. A non-root binding requires an existing stable root document ID.
Bindings are opt-in per worktree. `.camp/workspace.json` holds public refs only;
private profile mapping and absolute launcher live under Camp's client config dir.
Use `CAMP_CLIENT_CONFIG_DIR` for an isolated setup. Workspace configuration does not create spaces or change ACLs. The wizard registers
a separately managed compatible source; it does not edit an installed plugin cache
or publish a fork.

## Native behavior

- Startup reads local refs without network. Native using-superpowers then reads
  Camp guidance through MCP. Codex uses skill start rather than a fictional hook.
- task-brief/task-start/task-done record execution/task checkpoints. Verification records the command, output digest, tested HEAD and dirty-state digest.
  A failed test
  keeps its original exit code and cannot produce task.verified.
- Design/plan skills record snapshots and explicit, version-specific approvals.
  Review/handoff skills preserve source refs and restrictions.
- The ledger stores each full immutable envelope before a save attempt. Unconfirmed
  saves remain visible. Resume retries saves, then validates pinned source hashes;
  it never repeats tests/commits as a save retry. Ownership is checked before replay.
  Missing/empty ledgers fail closed; cleanup requires matching plan/binding and all saves.
- Child agents receive binding and task/execution refs in their briefs; workers
  use separate result ledgers and inherited identities. Only the coordinator writes
  aggregate briefs. Camp server ACLs remain authoritative.

The public CLI supports `bootstrap`, `check`, `map`, `read`, `configure`, and raw
`checkpoint --file FILE` (or stdin). Native helpers use `record`, `refs`, `resume`
and `cleanup-check`. All require `--json`; stdout is structured, diagnostics go to
stderr. Exit codes: 0 success/disabled, 2 invalid, 3 denied, 4 unconfirmed/unavailable,
5 conflict. The [JSON schema](../../installer/workspace/contract-v1.json) describes
checkpoint envelopes; runtime validation also checks approvals and revision fences.
The existing sandbox has a 64 KiB code limit: oversized serialized checkpoints are
rejected before native ledger insertion; no silent truncation occurs.

See [evaluation](../../docs/evaluations/superpowers-integration.md) for what was
actually verified and what remains unverified.

Design-to-plan transitions use a new plan ledger and `record --inherit-ledger
DESIGN_LEDGER`. This carries the existing workflow identity and approved design
refs explicitly. `resume` and `cleanup-check` both require `--plan PLAN` in addition
to the ledger and repo; viewing another workspace never retargets a pending ledger.
