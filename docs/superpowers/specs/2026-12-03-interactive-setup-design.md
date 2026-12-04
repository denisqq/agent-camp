# Interactive Camp setup

User approved a Bubble Tea wizard on 2026-12-03. This extends the existing Cobra
CLI and installer; it does not replace the noninteractive command interface.

## User experience

`camp setup` in a terminal opens a keyboard-driven wizard: connection (new local,
existing URL or saved profile), agent multiselect, optional Superpowers integration,
optional binding of the current folder, then an explicit summary/apply screen.
A repeat run offers full setup, agents, integrations or read-only installation check.
Saved choices are shown again. Saved connections retain their named profiles; a new
remote connection gets its own profile instead of retargeting the existing local alias. Detected clients are labelled; all supported clients
remain available. Esc goes back, Ctrl-C cancels before applying anything.

The wizard collects choices only. Existing setup/connect/doctor/workspace components
perform the actual operations. A post-setup space picker uses discovered names and
IDs, then confirms an optional whole-space binding. No Git repository is required
for Camp itself. Progress/errors remain visible and a failed section can be retried.

JSON, non-TTY, `--non-interactive` and existing flag-driven calls never prompt.
An explicit `--interactive` can request the wizard, but cannot steal stdin carrying
JSON, PostgreSQL credentials or a pipeline. User input is never shell-evaluated.

## Superpowers

Selecting Superpowers prepares a managed, pinned source bundle with the existing
three native patches. Upstream archive is fetched over HTTPS and checked against a
pinned SHA-256. Extraction rejects traversal/links and oversized archives; Git applies
the embedded patch series in a staging directory. A manifest protects managed source
from overwriting user edits. Installed plugin caches and original source stay intact.

Codex uses a skills symlink to the managed source. Claude uses a named local-directory
marketplace through native user settings. Existing enabled Superpowers sources are
shown as source switches in the summary and disabled when the replacement is enabled;
other settings/plugins are preserved. An existing real skills directory or a conflicting
marketplace entry is a visible conflict. The result is pending client reload, not proof
of model activation. Source compatibility and prior live-test limits remain explicit.

## Implementation choices

Bubble Tea v2.2.0 is the user-approved runtime dependency. Use its own model/update/view
API with a small internal selection/input model; do not add Huh. Terminal detection uses
Bubble Tea's existing terminal dependency. UI state and side effects are separate and
tested independently. Existing server semantics and storage formats do not change.

## Acceptance

Keyboard navigation/back/cancel and summaries work in a real PTY. Cancellation has no
installer side effects. Noninteractive flags/JSON behave as before. Invalid URLs and
incompatible integration/client choices cannot be applied. Source installation is
idempotent and preserves edits; archive integrity and path protections are tested.
Both native client registrations are checked in isolated home directories. Full Go
build/test/vet and targeted race pass; actual live accounts are not modified by tests.
