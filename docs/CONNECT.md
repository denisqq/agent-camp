---
slug: /connect
sidebar_position: 2
---

# Connect another device

`camp setup` prepares a local server and connects the selected harnesses. To join
an existing Camp, use `connect`; it saves a verified device profile and installs
the same MCP bridge, workflow skill and user-wide startup instructions. You can
also run `camp setup` in a terminal and choose an existing server in the wizard.
Start a new session in each configured client to load its Camp tools.

## Open registration

On a server configured for open registration, a new device needs only its URL:

```bash
camp connect codex hermes --server https://camp.example.com
```

No invitation or existing profile is required. Camp creates a separate user and
device credential, verifies access, and installs both harness integrations.
Repeating the command reuses the saved device identity. The first client named
on the command line is recorded with that identity as its client type; the
server uses it only to tell installs apart by client and never for access.

Ask the operator for an invitation if the server uses [invitation-only access](SERVER-ACCESS.md).

When `connect` installs Codex, it prints an approval hint: non-interactive
`codex exec` cannot confirm the `start` and `run` tools, so open interactive
Codex, check the request and choose a one-time "Allow". `camp doctor` repeats
the short form after a profile whose Codex configuration carries its Camp
bridge; the configuration file alone never predicts a refusal.

## Checking a connection

Run `camp doctor --profile work` with your profile name to check connectivity
without writing. Start a new session in the configured client and call
`map()` to verify that the client loaded the Camp tools.

**Update the CLI, server and runner before testing writes.** Older versions
of `camp doctor --write` can overwrite and delete an existing document at
`/doctor/installation-check` even against a new server. Use the read-only
check until you have updated the CLI.

To test a real write, run `camp doctor --profile work --write --json`.
The equivalent `camp client doctor` accepts the same flags. Omitting
`--profile` tests every saved profile, including profiles on the same server.
Each check verifies the registered agent, owner and saved workspace. The
server stages a fresh document, reads it back and commits its deletion.
This leaves one revision in history. The check requires read and write
access and does not verify a later read from another session.

The JSON array reports connectivity in `state` and the write in `write_status`.

| Write status | Meaning and next step |
|---|---|
| `passed` | Camp confirmed the change. Use `workspace`, `change_id` and `probe_path` to locate the deletion. |
| `not_attempted` | No run was sent. Check registration, credentials, the saved workspace and server support. |
| `failed` | The server refused the write or confirmed no changes. Check permissions and workspace history. |
| `unconfirmed` | The write might have committed. Inspect history at the path in `detail` before attempting another write. Check runner compatibility. |

With `--write`, the command exits with 0 only when at least one profile was
selected and every check passed. Otherwise it prints the report and exits
with 1. Read the report for individual results even when the command fails.

## Invitation to a closed server

Ask the operator for the server URL and a one-time invitation. On your device, run:

```bash
camp connect codex hermes --server https://camp.example.com
```

Paste the invitation code when prompted. For automation, provide it on stdin
with `--invite-stdin`, never as a command-line argument.

## Add clients to a saved connection

Use the profile name printed when you connected:

```bash
camp connect gemini --profile camp-example-com
```

Use `--profile work` with `--server`
to name a new connection. Local setup keeps `local`; remote connections use
separate profiles. Repeated commands reuse verified access and reconcile the
selected integrations. An interrupted connection resumes its pending attempt.

## Compatibility

Both the client and server must support device connections. Older servers return
an upgrade instruction for new-device onboarding; existing saved profiles and
the low-level `camp register` command remain supported. Remote secret exchange
requires HTTPS; loopback HTTP is supported for local setup.
