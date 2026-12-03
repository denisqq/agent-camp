# Interactive setup evaluation

Date: 2026-12-03. Local implementation, not released.

## Implemented

Bare `camp setup` in a real terminal opens a Bubble Tea v2.2.0 wizard. It chooses
connection, clients, optional managed Superpowers v7.0.2 source and optional folder
binding, then previews native source switches and affected paths before applying.
Repeat setup offers agent/integration configuration and read-only connection checks.
Saved named connections are reused directly. New remote wizard connections receive
separate endpoint-derived profiles; the old local alias is not silently retargeted.

JSON, non-TTY, flags and --non-interactive preserve the deterministic CLI path.
--interactive cannot consume database credential stdin. Agent clients are detected
without launching them. The wizard model does not execute installation operations.
The optional space picker pages actual discovery, labels partial/read-only results,
and confirms a whole-space binding before saving it. Final checks verify HTTP identity
and MCP discovery; they do not prove a running agent loaded the source.

Superpowers source is downloaded from an exact GitHub commit with a pinned SHA-256,
extracted with traversal/link/size protection, patched in staging and renamed into a
private managed cache. A content manifest catches edits. Codex receives a native
skills symlink; Claude receives a local-directory marketplace. Original sources,
other settings/plugins and installed plugin caches are preserved. User-level enabled
Claude Superpowers sources switch explicitly; app/project-scoped plugins are not edited.

## Verification

- Unit tests cover model navigation/back/cancel/URL/summary, automation and stdin
  routing, preview gating, saved profiles, action dispatch and failed-step stopping.
- Installer tests cover archive traversal/links, real pinned archive application,
  checksum/content protection, client config preservation, source switches and reruns.
- Profile tests cover named setup without overwriting local, profile-scoped client
  progress, and existing mixed-case/underscore profile names.
- A real PTY smoke exercised navigation/invalid URL/cancel with no installation writes.
- A full PTY run against isolated HTTP/MCP fixture installed both native client
  registrations and managed source, chose/confirmed a space and verified the connection.
  A subsequent noninteractive JSON run parsed cleanly and contained no terminal escapes.
- Claude's local plugin validator exposed a marketplace/manifest version mismatch;
  the managed metadata now uses the same derivative version for both entries.

## Limits

The full PTY server is a protocol fixture, not a production deployment. Native registration
and source validation are distinct from model activation after client reload. Prior live
Claude OAuth, cross-harness/compaction and macOS validation limits remain documented in
the Superpowers evaluation. This installer does not manage project/app-scoped duplicate
plugins or overwrite an unmanaged real Codex skills directory. A failed stage can leave
previously confirmed stages applied; errors preserve concrete progress for retry.

## Independent review fixes

One fresh read-only whole-branch review found four actionable issues. Regression
tests first reproduced them, then passed after a single fix pass:

- Saved connections now pass their actual server URL to client installation.
  Tests exercise the production callbacks and actual client configuration writes.
- Back navigation invalidates asynchronous preview generations and clears pending
  state, so deselecting an integration cannot leave confirmation blocked.
- Saved profile names are restored and preferred over same-endpoint matches;
  another account on the same server is not selected by default.
- An explicit interactive --bind uses that space directly, matching the summary.
  A callback test and real PTY rerun verify that no second picker opens.

A fresh full PTY installation and a saved-connection rerun both passed. The latter
used two profiles on the same endpoint and confirmed the selected profile in the
written Codex MCP args. Native Claude plugin validation passes with matching managed
marketplace/manifest versions. These checks cover configuration, not live model behavior.

Final check chain after review fixes passed: go build ./..., full go test -count=1
./... (real sandbox/native helpers and pinned source enabled), targeted race for
CLI/setup/workspace/source packages, go vet ./..., git diff --check and CLI dependency
boundary check. No deferred minor review findings. Managed plugin validation passed
without the earlier version warning.
