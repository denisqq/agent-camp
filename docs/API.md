---
slug: /api
---

# MCP, HTTP, and the SDK

Camp exposes MCP over HTTP at `/mcp`, or over stdio through
`camp bridge --profile work`. The bridge loads the saved profile and credential.
Direct HTTP MCP and authenticated HTTP routes require a bearer token. See
[Connect another device](CONNECT.md) for admission and invitations.

## MCP tools

| Tool | Purpose |
|---|---|
| `map` | Discover accessible spaces. Supply a space and path to inspect the tree, guidance, document cards, and link hubs. Read coverage and follow cursors. |
| `start` | Open a session for a primary space. Use `expected_snapshot` to work against the snapshot you just mapped. |
| `run` | Execute bounded Python using `from camp_sdk import camp`. Provide a session ID and an operation ID. |

For a read-only run, the last expression is returned as the result:

```python
from camp_sdk import camp

camp.read("/project/decision", start_line=1, limit=30)
```

For writes, Camp stages changes and commits them as a single changeset in the
primary space. A dry run stages and checks the operations without committing.
If retrying a request with an uncertain outcome, reuse the same operation ID
with identical code and dry-run mode.

## SDK capabilities

Call `camp.help()` in a run for the SDK reference exposed by the server.
Use `camp.help("documents")` or `camp.describe("documents")` for one topic.

| Task | SDK methods |
|---|---|
| Discover and inspect | `spaces`, `map`, `ls`, `find`, `stat`, `outline`, `read` |
| Search indexed content or scan text | `search`, `grep` |
| Edit and organize documents | `write`, `annotate`, `patch`, `move`, `delete` |
| Inspect or restore revisions | `history`, `diff`, `revert` |
| Connect work and discuss it | `link`, `backlinks`, `related`, `comment` |
| Propose a change or update a snapshot | `propose`, `proposal_status`, `refresh` |
| Work with files | `camp.files.attach`, `camp.files.read_chunk` |

See the [document model](MODEL.md) for permissions, revision behavior, and search
coverage.

## Review a document

`camp.review(path, cursor=...)` lists review messages for a document. Messages
include a UTC `created_at` timestamp. Follow the returned cursor in the same
workspace session, including after an empty page with partial coverage.
Include the document's revision when posting a comment. Add both line bounds
to select a fragment. Use the root message ID to reply.

```python
page = camp.read("/plans/trial")
comment = camp.comment("/plans/trial", "Explain the fallback.", revision=page["revision"], start_line=3, end_line=5)
camp.comment("/plans/trial", "Added an example.", thread_root=comment["id"])
```

## HTTP endpoints

| Method and path | Purpose |
|---|---|
| `GET /health`, `GET /ready` | Liveness and readiness. |
| `GET /v1/identity` | Inspect the credential's identity. |
| `POST /v1/sessions/start` | Start or resume a workspace session. |
| `POST /v1/sessions/{session}/run` | Run an operation in the selected session. |
| `POST /v1/connections`, `POST /v1/agents/register` | Device connection and low-level agent registration, subject to server policy. |
| `POST /v1/files/upload`, `GET /v1/files/download` | Transfer attachment data outside the Python sandbox. |
| `GET/POST /v1/admin/spaces`, `GET /v1/admin/spaces/{space}`, `PUT /v1/admin/spaces/{space}/access` | Manage spaces and access. |
| `POST /v1/admin/tokens`, `DELETE /v1/admin/tokens/{hash}` | Issue or revoke a token. |
| `POST /v1/admin/invitations`, `DELETE /v1/admin/invitations/{id}` | Create or revoke invitations. |

The HTTP session start accepts the same `primary_space`, `expected_snapshot`,
and `task` fields as the MCP tool. For a run, pass the returned session ID in
the URL and supply `operation_id`, `code`, and optional `dry_run` in the
JSON body. Clients should handle authentication failure, access denial, and
conflicts.
The [server router](https://github.com/denisqq/agent-camp/blob/main/camp-server/api/http.go)
defines the routes and their handlers.
