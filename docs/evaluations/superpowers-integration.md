# Superpowers integration evaluation

Date: 2026-12-02. Local implementation, not published or installed in a live harness.

## Implemented

- Camp client package `installer/workspace`: strict public/private bindings,
  explicit private profile, bounded MCP access with no credential redirects.
- `camp workspace`: bootstrap/check/map/read/configure/checkpoint plus native
  record/refs/resume/cleanup-check helpers. Configure is preview-first (`--apply`).
  Ledgers pin their worktree, canonical plan and binding scope before replay/cleanup.
- Checkpoints save directly through existing start/run. Same ID/hash is idempotent
  across sessions; changed content or stale brief is rejected. Event+brief commit
  atomically; accepted requires fresh-session content/revision readback.
- The ordinary Superpowers progress ledger retains immutable envelopes before
  saving. No separate queue or delivery worker. File locking serializes ledger
  updates. Cleanup checks reject unsaved checkpoints; resume saves before validating
  current source hashes. A later draft does not inherit an older approval. Task start rejects changed approved
  inputs. Missing/empty ledgers fail closed. Native verification includes the actual
  command, output digest, tested HEAD and whole-repository dirty-state digest; raw
  test logs remain local. Explicit design-ledger inheritance preserves approvals
  and identity through design → plan → execution.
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

- Codex CLI 0.164.0 completed one isolated smoke: loaded patched using-superpowers
  and the existing using-agent-camp skill, read fixture guidance/marker via MCP,
  wrote /work/codex-smoke and read revision 68ecc37a-7e44-4e28-8aeb-7fc2fef7b054 back.
  A separate CLI read confirmed the marker/revision. MCP approvals were explicit
  per-tool overrides only for this temporary test. This is a basic read/write smoke,
  not isolated proof of every patched instruction or compaction/cross-harness handoff.
- Claude Code 2.1.239 loaded the local plugin, then authentication failed because
  its OAuth session was expired and could not refresh. No user login/config changed.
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

## Review and decisions

A fresh read-only review found four important issues. Regression tests now cover
verification evidence/dirty code, fail-closed missing ledgers, plan/binding ownership
before replay, and design → approval → plan → approval → execution continuity.
Additional task-start checks reject changed approved inputs before another step.

Implementation decisions relative to the draft plan:
- Explicit Binding argument for SaveCheckpoint keeps reads independent of write scope;
  the public Go signature differs from the draft.
- Native record/refs/resume/cleanup-check commands reuse the ordinary ledger;
  this adds CLI surface without creating a second store.
- Worker ledgers remain separate with explicit inherited identity; SDD must carry refs.
- Empty root_document_id is valid only for / because a space root is not a document.
- The 256 KiB admission ceiling also obeys the existing 64 KiB generated-code limit;
  some large snapshots are rejected, and nothing is silently truncated.
- User implementation authorization supersedes historical plan-only notes; changes
  remain local and unpublished. Pilot/live adoption is separate evidence still pending.

Review boundaries retained: existing server/store/ACL/sandbox internals were unchanged;
macOS/Windows/WSL and real GUI profile environments were not exercised. Crash/power-loss,
disk-full, hostile ledger editing/concurrent external mutation and live-scale lookup
beyond the explicit scan bound are not claimed verified. Supplied review/handoff
artifact meaning, actual human approval and model compliance still require judgment.

Final local check chain after review fixes: build, full Go suite (with real sandbox,
compiled CLI and native helper checks), targeted race suite, vet, source patch apply
and upstream hook/workspace tests all passed. Upstream's optional strace-only child
process count check skipped because strace was unavailable. Applied-source whitespace
checks also pass; unified patch context whitespace is excluded from container-file
whitespace checks through .gitattributes.
