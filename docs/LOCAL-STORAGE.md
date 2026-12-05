---
slug: /local-storage
---

# Local document storage

By default, Camp stores workspace documents, revisions, and its workspace tree
on the server's disk. The server reads and writes this directory directly.
To use object storage instead, see [S3 document storage](S3.md).

For a native server, set `CAMP_STORE=file` to select this backend explicitly.
If you set `CAMP_ROOT=/srv/camp`, Camp stores workspace objects under
`/srv/camp/objects`. Use a directory writable by the server process.

The published [local Compose example](https://github.com/denisqq/agent-camp/blob/main/examples/compose/local.yaml)
mounts persistent volumes at `/data` and `/config`. From the checkout root,
initialize a new installation and start Camp.

```bash
docker compose -f examples/compose/local.yaml run --rm camp setup
docker compose -f examples/compose/local.yaml up -d
```

You can use [SQLite](SQLITE.md) or [PostgreSQL](POSTGRESQL.md) for control data.
Keep documents and control data in your backup plan. See
[storage and recovery](OPERATIONS.md#storage-and-recovery).
