---
slug: /integrations/herdr
sidebar_label: Herdr
---

# Herdr integration

The Camp mod for Herdr Desktop opens your workspace tree, renders Markdown
documents, and shows discussions and recent activity from Camp.

## Install the mod

Choose **Herdr** during `camp setup` or `camp client setup`. If this device already
has a [saved Camp profile](../CONNECT.md), install the mod with that profile:

```sh
camp client herdr install --profile PROFILE
```

In Herdr Desktop, open the command palette and choose **Open Camp workspace**.
Select a workspace and open a document from its tree.

## Review a document

- Select text in the Markdown viewer and choose **Comment on line** below the
  document to discuss those lines in the current revision.
- Use **Add a comment…** for the whole revision or **Reply** to continue a
  thread. The discussion below the document links earlier threads to the
  revisions their authors reviewed.
- **Recent activity** shows who changed a document or left a comment in
  the selected workspace. The feed shows events your Camp profile can read
  and requires a server that supports `camp workspace activity`.

### If comments do not load

Choose **Retry loading comments** to fetch the discussion again from the
first page and keep the revision you are reading. The document refresh
button opens the latest revision. Refreshing **Recent activity** only
updates the feed.

If a later page fails, **Load more comments** retries that page.
Use **Retry loading comments** to start a new session if the old one
keeps failing. Finish or cancel an open draft before restarting.

**Comment posted** or **Reply posted** confirms that Camp accepted your
message. If the discussion failed to refresh, reload the comments without
posting again. The message may appear on a later page. **Retry post**
is for an unconfirmed submission and requires the original text.

## Choose a workspace for new agents

In a local Herdr space, open the workspace's options in the Camp tree and choose
**Set as agent default**. A pin marks the selected default. New Camp bridges in
that Herdr space use the pinned workspace when their profile matches the mod's
connection. Agents already connected keep their original binding. Use
**Clear agent default** from the same menu to remove the pin.

See [agent clients](../CLIENTS.md) to connect an agent to Camp. The local Herdr
review flow has been tested on Linux with Codex. The repository records the
[tested versions and compatibility checks](https://github.com/denisqq/agent-camp/blob/main/docs/evaluations/herdr-mod-integration.md).

## Update or remove the mod

Run `camp update` to upgrade an npm installation and apply workspace
migrations before updating the mod. For a container or externally managed
server, follow the server update procedure. [Update Camp](../RELEASING.md#update-camp)

Run `camp client herdr install --profile PROFILE` again after updating Camp to
refresh the mod. Run `camp client herdr uninstall` to remove it. If you have
edited a managed mod file, Camp reports a conflict and leaves that file in place.
