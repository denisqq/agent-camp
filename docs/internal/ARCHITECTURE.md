# Implementation boundaries

See the [system architecture](../ARCHITECTURE.md) for deployment boundaries and the path of a run.

## SQL storage

`camp-server/sqldb` owns connection pools, serialized schema initialization, and
the prepared goqu DSL. The control store builds common queries through that DSL;
SQLite and PostgreSQL search SQL is explicit. PostgreSQL uses generated
`tsvector` values, a GIN index, and phrase queries with the `simple` dictionary.
Index sync locks the space checkpoint before selecting the source HEAD and
commits rows and watermark together. PostgreSQL query pages use repeatable read.

## Shared onboarding boundary

`installer/connection` is client-only orchestration shared by setup and connect:
resolve an endpoint/profile, persist a pending device claim, establish and verify
access, and save private credentials before the profile. The CLI's shared batch
installer then reconciles selected harnesses. Only local setup acquires a runtime
and prepares/starts camp-server.

`camp-server/camp.ConnectionService` resolves admission for `/v1/connections`.
The SQL control store reserves invitation/claim identity state, the workspace
store publishes a stable CAS grant operation, then SQL atomically inserts the
principal, activates the agent and completes the claim. Invitation admin routes
require authenticated administrator authority. SQLite and PostgreSQL use the
same contract; claim and invitation rows participate in control import. Nothing
from this flow exposes a new Monty callback or MCP SDK method.

Invitation reservation and identity allocation are one SQL transaction. The
workspace grant uses normal CAS Commit with a fixed claim operation/fingerprint,
so even a pending retry cannot restore an independently removed ACL grant.
Principal insertion, activation and the completed claim receipt are finalized in
one control transaction after rechecking owner/issuer/invitation state. Principal
hash collisions fail rather than overwriting existing credentials. Exact completed
replays return metadata without regranting access or reviving revoked credentials.
