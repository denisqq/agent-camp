---
slug: /sqlite
---

# SQLite control database

SQLite is Camp's default control database. It stores identities, credentials,
invitations, sessions, and operation receipts in `control.sqlite`. A separate
`index.sqlite` stores the rebuildable search index. SQLite works with either
[local document storage](LOCAL-STORAGE.md) or [S3](S3.md).

For a fresh installation, use the default settings or explicitly set
`CAMP_DATABASE_DRIVER=sqlite`. SQLite runs inside Camp and needs no database
server. The files default to the data directory. With the published Docker
image, persist the `/data` volume. For a native server, use
`CAMP_CONTROL_PATH` and `CAMP_INDEX_PATH` if you need individual paths.

## Connection settings

Set these variables in the server environment or in the env file for a
SQLite-capable Compose example. Recreate the Camp container after editing
its environment. Both the control database and the search index use the
settings on every physical connection.

| Variable | Default | Effect |
|---|---|---|
| `CAMP_SQLITE_BUSY_TIMEOUT` | `5s` | How long SQLite waits for a database lock. Use a whole number of milliseconds, for example `750ms` or `10s`. Use `0` to return immediately on contention. |
| `CAMP_SQLITE_SYNCHRONOUS` | SQLite driver default | Set `FULL` for a WAL sync at every commit, or `NORMAL` to reduce syncs. With `NORMAL`, a power failure can lose recent acknowledged transactions. `EXTRA` behaves like `FULL` in WAL mode. |

Camp uses WAL journaling, enables foreign keys, and keeps one open connection
per database file. PostgreSQL pool settings apply only to PostgreSQL.
See [SQLite PRAGMA documentation](https://sqlite.org/pragma.html#pragma_synchronous)
for the durability guarantees.

## Backup and migration

Keep a SQLite-aware backup of the control database separately from workspace
archives. Camp can rebuild the search index from document storage. To change
an existing installation, see [migrate from SQLite](POSTGRESQL.md#migrate-from-sqlite).
