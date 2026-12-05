# Developing Camp

## Checks

Two binaries ship from this repository: `camp` (client: onboarding,
bridges, local service management) and `camp-server` (server runtime for
process managers and containers). Both are cobra CLIs over the shared
internal packages.

Use the Go version from [go.mod](https://github.com/denisqq/agent-camp/blob/main/go.mod). The full check chain is:

```bash
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

`just check` runs build, tests, and vet. `just race` runs the race detector.
Race checks are required for changes touching storage, sessions, or the runner.

## Real Python runner

Install the existing locked dependencies and enable the integration tests:

```bash
uv sync --project runner --frozen
export CAMP_TEST_PYTHON="$PWD/runner/.venv/bin/python"
go test -count=1 ./camp-server/runner ./camp-server/api
```

The runner suite exercises SDK calls, sandbox restrictions, timeouts, output
limits, and process recovery. The MCP suite runs returned `start` examples,
reads and writes documents, checks retries and concurrent sessions, and verifies
rollback with self-contained test data. Neither requires external seed files.
Tests skip the real runtime when `CAMP_TEST_PYTHON` is unset.

To include S3 contract and MCP stack checks, set `CAMP_TEST_S3_ENDPOINT` to a
reachable disposable MinIO instance configured with access key `camp-local-test`
and secret key `camp-local-test-password`. Tests create buckets named
`camp-contract` and `camp-stack-<id>`; use a test deployment.

After runner or Docker dependency changes:

```bash
docker build -t agent-camp:dev .
```

The full container path (setup server → serve → register → write/read →
replace container with the same volumes) is exercised by:

```bash
scripts/smoke-container.sh
```

Published-image Compose examples live in `examples/compose/` (directory
storage and S3); publishing the versioned images themselves is a release
operation requiring approval.

For a live write through the server, follow the [quickstart](https://github.com/denisqq/agent-camp/blob/main/README.md#quickstart).
The runner executable paths must be absolute.

## Naming compatibility

The public CLI, SDK, environment variables, and packages use Camp. The internal
curation subject `brain-curator` keeps its historical name because persisted ACLs
may grant that exact subject access. Renaming it requires an explicit migration
of stored grants; it is not a public SDK name or an alias for `camp_sdk`.

## PostgreSQL tests

Set `CAMP_TEST_DATABASE_URL` to a disposable PostgreSQL database URL whose role
can create/drop databases. Each integration fixture creates its own randomly
named database and removes only that database. The control and index contract
suites run for both SQLite and PostgreSQL, including search ACL filtering,
restart/rebuild, optimistic updates and import rollback. PostgreSQL cases skip
when the variable is absent; CI supplies it and runs the complete matrix.

```bash
CAMP_TEST_DATABASE_URL='postgres://camp:camp-test-only@localhost:55432/camp?sslmode=disable' go test -count=1 ./...
```

The example `examples/compose/postgres.yaml` runs a source-built Camp with
PostgreSQL; document storage still follows Camp's file/S3 configuration.

## SQL projection scale checks

The index upgrades its disposable SQL schema transactionally. SQLite upgrades
rebuild FTS rowids; leave enough temporary disk space and time for that step.
PostgreSQL uses a path index matching bytewise query ordering and batches
projection writes. A literal `grep` with few matches can still scan a space,
while common full-text terms require ranking many candidates. See the
[100,000-document scale review](https://github.com/denisqq/agent-camp/blob/main/docs/evaluations/sql-projection-scale.md) for measured
plans, limitations and the opt-in scale check.
