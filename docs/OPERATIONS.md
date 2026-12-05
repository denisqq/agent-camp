---
slug: /operations
---

# Operate a Camp server

Run Camp locally with [setup](GETTING-STARTED.md), or run `camp-server` on your
own host. For containers, use one of the checked-in Compose examples:

| Deployment | Example |
|---|---|
| Local document storage | [local.yaml](https://github.com/denisqq/agent-camp/blob/main/examples/compose/local.yaml) |
| S3-compatible document storage | [s3.yaml](https://github.com/denisqq/agent-camp/blob/main/examples/compose/s3.yaml) |
| Camp and PostgreSQL in one Compose project | [postgres.yaml](https://github.com/denisqq/agent-camp/blob/main/examples/compose/postgres.yaml) |

Use HTTPS for remote devices. Choose [open registration or invitations](SERVER-ACCESS.md)
according to who should access the starter space. Keep server configuration,
credentials, and persistent storage outside disposable containers.

## PostgreSQL with Compose

See [PostgreSQL control database](POSTGRESQL.md) for connection URLs, Compose
commands, and migration from SQLite.

## Storage and recovery

Document content, revisions, and the workspace tree live on
[local disk](LOCAL-STORAGE.md) or in an [S3 bucket](S3.md).
[SQLite](SQLITE.md) or [PostgreSQL](POSTGRESQL.md) holds control data and the
search index. Choose the file storage backend and control database independently.

`camp-server backup` writes a workspace archive to stdout. `camp-server restore`
reads a workspace archive from stdin. Save the control database separately if
you need to preserve credentials and other control-plane state. The search
projection can be rebuilt with `camp-server index`. Review the command help
and test any restore against an isolated destination before using it on a live
instance.

## Verify the service

- `GET /health` checks that the HTTP process responds.
- `GET /ready` checks document storage and control-state readiness.
- `camp doctor --profile work` checks the saved client connection. Use
  `--write` for an end-to-end write/read test when the profile has write access.

See [release channels and installation recovery](RELEASING.md) for installed binary
and runtime locations and how to restore a missing executable.
