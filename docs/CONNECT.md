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
