---
slug: /server/access
---

# Manage device access

Choose how a new device joins your Camp server. Give team members the HTTPS
server URL and the [device connection guide](CONNECT.md).

## Invite a device

On the Camp host, create a one-time invitation:

```sh
camp invite create --public-url https://camp.example.com
```

Share the invitation code privately with the device owner. Invitations default to
15 minutes and admit one device of the instance owner into the configured
starter workspace. `camp invite revoke <id>` cancels an invitation; revoking an
already-consumed invitation does not revoke the issued agent credential.

## Enable open registration

Set the following fields in the server’s `camp.json`, then restart `camp-server`:

```json
"registration": { "mode": "open", "starter_workspace": "workspace" }
```

For a new server, `camp-server setup --open-registration` also enables it.
Anyone who can reach the server can then register and receive writer access to
the starter workspace. This does not grant administrator access or admission to
other spaces. Use HTTPS for remote connections. Set the mode to `disabled` and
restart to stop new public registrations; existing device credentials remain valid.
