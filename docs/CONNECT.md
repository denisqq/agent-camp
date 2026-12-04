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
Repeating the command reuses the saved device identity.

The operator enables this mode in the server's `camp.json`, preserving the other
settings, then restarts `camp-server`:

```json
"registration": { "mode": "open", "starter_workspace": "workspace" }
```

For a new server, `camp-server setup --open-registration` also enables it.
Anyone who can reach the server can then register and receive writer access to
the starter workspace. This does not grant administrator access or admission to
other spaces. Use HTTPS for remote connections. Set the mode to `disabled` and
restart to stop new public registrations; existing device credentials remain valid.

## Invitation to a closed server

On the Camp host, create an invitation without opening public registration:

```bash
camp invite create --public-url https://camp.example.com
```

On the new device:

```bash
camp connect codex hermes --server https://camp.example.com
```

Paste the invitation code when prompted. For automation, provide it on stdin
with `--invite-stdin`, never as a command-line argument. Invitations default to
15 minutes and admit one device of the instance owner into the configured
starter workspace. `camp invite revoke <id>` cancels an invitation; revoking an
already-consumed invitation does not revoke the issued agent credential.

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
