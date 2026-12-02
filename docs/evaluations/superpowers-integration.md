# Superpowers integration evaluation

Date: 2026-12-02. Local implementation, not published or installed in a live harness.

## Implemented

- Camp client package `installer/workspace`: strict public/private bindings,
  explicit private profile, bounded MCP access with no credential redirects.
- `camp workspace`: bootstrap/check/map/read/configure/checkpoint plus native
  record/refs/resume/cleanup-check helpers. Configure is preview-first (`--apply`).
- Checkpoints save directly through existing start/run. Same ID/hash is idempotent
  across sessions; changed content or stale brief is rejected. Event+brief commit
  atomically; accepted requires fresh-session content/revision readback.
- The ordinary Superpowers progress ledger retains immutable envelopes before
  saving. No separate queue or delivery worker. File locking serializes ledger
  updates. Cleanup checks reject unsaved checkpoints; resume saves before validating
  current source hashes. A later draft does not inherit an older approval.
- Three patches for upstream 7.0.2 at `22f0b463e7a5e579904dd6211a520321035526f7`:
  native bootstrap, inline/SDD events and child refs, artifact/approval/handoff skills.
  The installed plugin cache was not changed.

## Verification

The tests in `integrations/superpowers/checkpoint_test.go` run the actual Camp API,
store, MCP transport and Monty sandbox when CAMP_TEST_PYTHON is set. CLI tests also
use the compiled Camp binary when CAMP_TEST_CLI is set. This checks saves/replay,
atomic stale-brief rejection, concurrent recovery, moved document IDs, edited event
detection, whole-space root binding, and CLI preview/offline/recovery behavior.

`verify-patches.sh` applies the whole series to a disposable pinned source copy,
then runs upstream hook tests and workspace bootstrap/task/SDD/artifact contracts.
The ordinary Go suite still runs client fixture tests without requiring Python;
real sandbox tests explicitly skip when the runtime is not configured.

## Limits and remaining evidence

- No actual interactive Claude Code or Codex session has been run against the
  patched Superpowers source. Native instruction following, compaction and
  cross-harness handoff remain unverified. Source patch tests do not prove these.
- No user pilot or adoption measurements. The plan's 5–8 person pilot is future
  product validation, not a local code check. No upstream PR was sent.
- Linux runtime tested here. macOS is a source target, not a verified live install;
  Windows/WSL is outside the initial support claim.
- Document ID resolution currently scans at most 2,000 visible records through
  bounded find pages and fails closed if unresolved; no guess by title/path.
- Existing sandbox code limit is 64 KiB. Checkpoints have a 256 KiB admission ceiling
  but their generated code must also fit; large artifacts need smaller snapshots.
- Native skills enforce meaningful checkpoint/approval moments and preserve evidence.
  Those behavioral instructions still require live harness validation. The CLI
  validates schema/identity/fences; it cannot establish that a claimed human approval
  actually occurred or that a model followed cleanup instructions.
