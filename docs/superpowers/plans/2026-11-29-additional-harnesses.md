# Additional harnesses implementation plan

> **For agentic workers:** Use superpowers:executing-plans, task by task.

**Goal:** Install full Camp integrations for Hermes, Gemini CLI and OpenCode and document version support.

**Architecture:** Extend the existing preflight/file-edit pipeline with native YAML/JSONC renderers and profile-specific locations. Share the existing workflow skill and managed bootstrap; keep credentials behind the Camp bridge.

**Tech Stack:** Go, go.yaml.in/yaml/v3 v3.0.6, github.com/tailscale/hujson v0.0.0-20261128205455-cb690bbf4833.

**Spec:** docs/superpowers/specs/2026-11-29-additional-harnesses-design.md

## Global constraints

- Default to user scope; never modify real user configuration during validation.
- Preserve unrelated settings/comments; reject ambiguous configuration before writes.
- Preview is offline, contains only owned additions, and launches no harness.
- No engine or storage changes. Pin compatibility evidence, not guessed minimums.

## Review focus

- YAML aliases/merge keys and duplicate JSONC keys must not silently redirect writes.
- Existing higher-priority configuration must not shadow generated files.
- Context filename overrides must not make startup instructions inert.
- Hermes first-run identity must not be replaced by Camp's bootstrap.
- Multiple installed clients must not duplicate managed instructions.

### Task 1: Native configuration renderers

**Files:** new `camp-cli/clients/config_native.go`, `config_native_test.go`; go.mod/go.sum.

**Interfaces:** `mergeNativeServer(old []byte, client Client, name string, profile profiles.Profile) ([]byte, error)`.

- [x] Add failing tests that a native server merge preserves foreign entries/comments, is idempotent, rejects duplicate keys and wrong mapping types, and refuses ambiguous YAML merge/alias targets.
- [x] Run `go test ./camp-cli/clients -run Native` and observe the expected failures.
- [x] Implement node-based merges, retaining comments and exact launcher/argument values. Pin the approved dependencies to the versions above.
- [x] Run the targeted tests green. Commit with the final reviewed change.

### Task 2: Full adapter and CLI integration

**Files:** `adapters.go`, `bootstrap.go`, `bootstrap_locations.go`, new `harnesses.go`, `harnesses_test.go`, `connect.go`, `setup.go`, CLI tests.

**Interfaces:** consumes `mergeNativeServer`; adds `ClientKeys() []string` and `KnownClient(string) bool` for setup/connect validation and help.

- [x] Add failing tests for user/project installation, repeated installation, preview privacy/no writes, custom profile directories, effective configuration precedence, context filename overrides, malformed files and symlinks.
- [x] Test that Hermes project scope and missing/empty SOUL.md fail before any files change.
- [x] Test explicit OpenCode schema selection: `opencode` writes v1, `opencode-v2` writes v2; mismatched existing configuration fails rather than being migrated.
- [x] Implement native locations and bootstrap delivery in the existing preflight pipeline. Preserve Hermes identity, Gemini context overrides and OpenCode effective configuration.
- [x] Wire the shared client registry into setup/connect validation, help and completion.
- [x] Run `go test -count=1 ./camp-cli/...` and `go test -race -count=1 ./camp-cli/...`. Commit with the final reviewed change.

### Task 3: Documentation, native probes and final verification

**Files:** README.md, docs/DEVELOPMENT.md, docs/evaluations/camp-bootstrap.md.

**Interfaces:** documents the keys and scopes implemented in Task 2; consumes the approved spec's validation targets.

- [x] Probe pinned harness parsers, skill discovery and context loading in disposable profiles. Record exact versions and commands.
- [x] Add README support/version table, installation examples, scope limits and removal guidance. Label unavailable live checks separately from passing fixture tests.
- [x] Run `go build ./...`, `go test -count=1 ./...`, `go vet ./...`, the client/server dependency-boundary check and `git diff --check`.
- [x] Request fresh whole-change review; resolve important findings and rerun affected checks.
- [x] Complete reviewed changes and record validation evidence and limitations.

## Execution ledger

- Design and both dependencies approved by user.
- Feature branch: `codex/additional-harnesses`, based on merged PR #5 at `8e55f83`.
- Ruling: implement inline on a separate feature branch in the existing checkout.
- Ruling: expose `opencode` for v1 and `opencode-v2` for v2. Explicit keys permit deterministic offline previews without launching a harness or guessing a version from an empty config.
- Ruling: Hermes requires an initialized profile with SOUL.md. Missing/empty identity fails before writes; this preserves the harness's own first-run identity rather than vendoring a changing default.
- Preflight: Task 2 consumes Task 1's renderer; Task 3 documents Task 2's registry and scopes. No conflicting interfaces.
- Initial dependency installation was delayed by an automatic approval review usage limit. The next user-authorized execution succeeded; both versions are pinned.
- Tasks 1–2: native merges and full adapters implemented with RED→GREEN tests. User/project CLI suites and client race suite passed.
- Task 3: native Gemini 0.71.1 and OpenCode 1.19.6 config/skill probes passed; Hermes source-runtime config/context/skill probes passed. Full Go tests with real Monty, build, vet and dependency boundaries passed before the final scoped review correction.
- Review findings fixed: preserve OpenCode fallback instructions, account for disabled Claude fallback flags, reject unsupported Gemini system context policies and interpolation-sensitive paths. Regression tests failed before each fix; scoped re-review returned no findings.
- Native OpenCode V2 and model compliance were not executed. README and the evaluation record explicitly state these limits.

- Final verification: build, full tests with real Monty, CLI race tests, vet and dependency boundaries passed on the final production code. Native renderer assertions also verify byte-stable reinstalls and parsed launcher/argument values.
