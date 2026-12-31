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

Enter one code of up to 200 bytes. In a terminal, press Enter to finish.
Ctrl+D after the code can leave the line incomplete. Camp rejects a terminal
line without a newline. Keep the entire line within 202 bytes, including
spaces and the LF or CRLF ending. A file or pipe ending without a newline
can contain up to 201 bytes on the first line. If the input is rejected,
use a new pipe for the retry so leftover bytes cannot become the next code.

### Resume an interrupted invitation

Resuming a replacement can switch the profile from the old agent to the new
one. Check which identity you want before resuming. Restart the client's
bridge process after switching, as an existing process can keep using the
old credential. Ask the owner to revoke any unwanted access.

If you ran `camp setup` or `camp client setup` without selecting clients, use
`camp connect generic` instead of `camp connect codex` in the examples.

If you lost the response, the device may already be registered. Resume the
saved attempt with the original server, profile, clients and agent name. Omit
`--invite-stdin` and `--reset-pending`. Do not supply another code. For example,
if you originally chose Codex, profile `work` and agent name `laptop`, run

```bash
camp connect codex --server https://camp.example.com --profile work --agent-name laptop
```

If Camp simply asks for an invitation on a new device, give it the code
when prompted. No reset is needed. A different agent name can also prevent
a retry. Restore the original name.

HTTP 403 means the current request was denied. An earlier request may have
succeeded even if the invitation has since been revoked. If the retry is
denied again, stop and ask the owner to check for an existing registration.

### Start over with a replacement invitation

Only abandon a saved attempt after checking with the owner. Resetting
discards the local attempt and **does not revoke any active agent**.
Without a new code, an existing profile may keep its old access. To supply
a valid replacement code privately in Bash, run

```bash
(
  read -rs -p 'Replacement invitation: ' invitation || exit 1
  printf '\n'
  printf '%s\n' "$invitation" | camp connect codex --server https://camp.example.com \
    --profile work --agent-name laptop --reset-pending --invite-stdin
)
```

Use `camp connect` for this step even if you started with `camp setup --server`.
Pass the clients from `setup --clients` as positional arguments. Use
`connect --agent-name` for `setup --name`. The `connect --name` flag names the
server entry in a client. Handle any setup-specific integrations and
`--bind` separately.

If the command returned a JSON profile with a `pending` list, the connection
already succeeded. Fix the installation error and retry **all** listed
clients with the same profile, without a new code or a reset.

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
