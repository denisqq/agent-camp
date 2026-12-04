# Interactive setup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Add the approved Bubble Tea installation wizard with native Superpowers setup.
**Architecture:** Bubble Tea collects options; existing installer functions apply them.
Managed Superpowers source and native client registration are a separate installer unit.
**Tech Stack:** Go/Cobra, user-approved charm.land/bubbletea/v2 v2.2.0, stdlib archive/HTTP/Git.
**Spec:** [Design](../specs/2026-12-03-interactive-setup-design.md).

## Global Constraints

- Keep JSON/flags/non-TTY deterministic; never consume piped credential stdin with TUI.
- No server/model/layout changes; CLI imports installer packages, not engine.
- Never overwrite unmanaged source directories or silently claim harness activation.
- Preview before side effects; user settings and original Superpowers source preserved.

## Review Focus

Cancellation/back navigation; changed flags vs saved defaults; partial setup and reruns;
archive/path/symlink attacks; client source switching and conflicting settings.

## Task 1: Bubble Tea model and CLI routing

**Files:** `camp-cli/setup_wizard.go`, `setup_wizard_test.go`, `setup.go`.
**Interfaces:** wizard model -> setup choices; automatic TTY routing with explicit opt-outs.
- [x] RED tests navigation/back/cancel, URL validation, summary and noninteractive policy.
- [x] Implement Bubble Tea model with no side effects in Update/View.
- [x] GREEN tests and manual PTY navigation/cancel. Commit.

## Task 2: Managed Superpowers installation

**Files:** `installer/superpowers/{source,clients}.go`, tests;
`integrations/superpowers/bundle.go` embeds the existing source patches.
**Interfaces:** preview/apply managed source and selected native client edits.
- [x] RED tests archive safety, checksums, config preservation, source switching and edits.
- [x] Implement pinned verified download/staging, patch application, source manifest,
  Codex symlink and Claude local marketplace with atomic config updates.
- [x] GREEN unit tests and real pinned-archive smoke in isolated homes. Commit.

## Task 3: Execute chosen sections, bind space and verify

**Files:** `camp-cli/setup_wizard_run.go`, setup/workspace tests, setup docs.
**Interfaces:** approved choices -> setup/connect/install; bounded discovery -> space picker.
- [x] RED tests correct selected actions, no apply on cancel, JSON/flag compatibility.
- [x] Connect wizard to existing setup, profile defaults, integrations and optional binding.
  Add noninteractive equivalents; display progress and explicit reload/remaining errors.
- [x] GREEN tests, full build/test/vet/race, PTY smoke and fresh final review. Commit.

Local implementation and verification: [evaluation](../../evaluations/interactive-setup.md).

Completed locally on 2026-12-03. Build, full Go suite, targeted race, vet, CLI engine
boundary check, real PTY cancel/install/saved-profile/bind/JSON scenarios and native
plugin validation passed. Fresh review findings were fixed with failing-then-passing
regression tests; remaining live/platform limits are in the evaluation.
