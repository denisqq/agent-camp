# SQLite and PostgreSQL installation choices

Status: implementation approved. Use goqu/v9 as a SQL DSL, database/sql,
pgx/v5/stdlib for PostgreSQL and the existing modernc SQLite driver; no ORM.

## Requested outcome

The installer offers SQLite or PostgreSQL for exactly the data currently stored
in SQLite: principals, users, agents, sessions, execution receipts, and search.
Both are supported choices. SQLite remains the default for existing installations.
Workspace documents stay in S3; existing file/S3 storage implementations are
unchanged. Do not add SQL object storage or migrate documents into a database.
Operational records remain excluded from workspace backups.

Expose the database choice through setup. Persist the selected driver and a
credential reference in configuration; store the whole connection URL privately. An environment-only connection string
is insufficient for the requested installation experience.

Changing backend for an existing installation requires an explicit control-data
migration and search rebuild. Selecting a backend during a new installation does
not require migration.

## Configuration and lifecycle

Add a `database` section with `driver: "sqlite" | "postgres"`; omitted means
`sqlite`. `CAMP_DATABASE_DRIVER` overrides that setting. Setup persists a
reference to a privately stored PostgreSQL connection URL;
`CAMP_DATABASE_URL` can override the connection for automation. Do not persist
secrets in `camp.json` or print them in configuration output, logs, or connection
errors. Missing or invalid PostgreSQL configuration fails startup rather than falling back to SQLite.

Keep existing SQLite path settings for SQLite mode. PostgreSQL mode opens no
SQLite databases. Use separate fixed `camp_control` and `camp_index` schemas in
the selected PostgreSQL database, with versioned transactional schema setup.
The database must already exist; Camp creates its schemas and tables using the
configured database role. Schema upgrades must serialize across initializers.
All pools close on shutdown and partial initialization failure.

Use `github.com/jackc/pgx/v5/stdlib` through the existing `database/sql` interface.
The user approved pgx and goqu when authorizing implementation.
Keep driver code server-side so the CLI does not import engine packages.

## Control store

Preserve the existing PrincipalStore, IdentityStore, and RunStateStore contracts.
Share record serialization and operation semantics; build control queries with
goqu's prepared SQL DSL. Isolate schema and search differences per dialect.
Do not introduce an ORM or a general SQL rewriting framework.

Use atomic inserts for create-only sessions and executions and conditional
updates for version checks. A duplicate execution must never replace its receipt.
Return the existing package sentinels for missing records and conflicts. Preserve
user-agent ownership constraints, historical ACL subjects, and all receipt fields.
Bind serialized JSON as text explicitly instead of relying on byte-slice coercion.

## Search projection

Implement PostgreSQL queries behind the existing index API. Use PostgreSQL full
text search with an explicit `simple` configuration, phrase queries, and a GIN
index; retain literal, case-sensitive substring matching for `grep`. Document
that tokenization, ranking, and snippets may differ from SQLite FTS5. Cover
short Russian words, multiword phrases, punctuation, and Unicode in tests.

Read each result page and its watermark in one repeatable-read transaction.
Use deterministic tie-breaking for pagination. Serialize projection updates per
space across connections; acquire the lock before selecting the source HEAD.
Publish document changes and their watermark atomically. Failed rebuilds must
never label a partial projection complete. Retain stale-cursor conflict checks,
authorization filtering, and explicit coverage/truncation information.

## Existing installations

Provide an explicit offline control-data migration command on `camp-server`.
Require the server to be stopped and outstanding runs to settle before migration.
Copy principals, users, agents, sessions, and executions from a read transaction
on the source SQLite database into one PostgreSQL transaction. Refuse a nonempty
target control schema. Preserve IDs, JSON records, versions, token hashes, and
receipt fingerprints; verify row counts before commit. Never delete the source
or automatically change the active backend configuration.

Rebuild the search index from workspace storage rather than copying SQLite FTS
tables. Document the sequence: stop service, back up control data, migrate,
select PostgreSQL, rebuild the index, and start service. Returning to the old
SQLite file after new PostgreSQL writes is not a data-preserving rollback.

## Validation and delivery

Run shared control and search behavior tests against both databases. Add actual
PostgreSQL integration coverage for competing session updates, duplicate
execution creation, receipt replay, concurrent index reads/updates, initialization,
restart, rebuild, and migration rollback. Tests use isolated schemas/databases;
CI must run PostgreSQL tests rather than silently skipping them.

Update runtime wiring, configuration output, deployment examples, CI, README,
architecture, development instructions, and the SQLite-specific AGENTS wording.
Document the existing single-server operating model; PostgreSQL support alone
does not establish multi-server support.

Required verification: `go build ./...`, `go test -count=1 ./...`,
`go test -race -count=1 ./...`, `go vet ./...`, both binary builds, dependency
boundary checks, and a live PostgreSQL-backed write/search/replay smoke test.

## References

- [pgx database/sql adapter](https://pkg.go.dev/github.com/jackc/pgx/v5/stdlib)
- [PostgreSQL transaction isolation](https://www.postgresql.org/docs/18/transaction-iso.html)
- [PostgreSQL text search](https://www.postgresql.org/docs/18/textsearch-controls.html)
