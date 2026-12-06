---
slug: /postgresql
---

# PostgreSQL control database

PostgreSQL stores Camp's control data, including identities, credentials,
invitations, sessions, and operation receipts. It also holds the rebuildable
search index. Document content and revision history live in the configured
local directory or [S3 bucket](S3.md). You can select PostgreSQL and S3
independently.

## Connect to an existing PostgreSQL server

Camp uses SQLite by default. To use an existing PostgreSQL 16+ server for
control data and search, create a database for this Camp installation. Give the
Camp role permission to create schemas, tables, and indexes in that database.
Put the connection settings in a private env file such as `.env` in the
checkout root.

```dotenv
CAMP_DATABASE_DRIVER=postgres
PGHOST=db.example.org
PGPORT=5432
PGDATABASE=camp
PGUSER=camp
PGPASSWORD='REPLACE_WITH_PASSWORD'
PGSSLMODE=verify-full
PGAPPNAME=agent-camp
```

Camp reads these values at setup and on each start. The password is a separate
value and needs no URL encoding. Keep the env file private and use a database
address reachable from the Camp container. With `verify-full`, the server
hostname must match its certificate and the container must trust the CA.

## Connection options

Camp uses [pgx v5.7.6](https://pkg.go.dev/github.com/jackc/pgx/v5@v5.7.6/pgconn).
The Compose files forward these variables to the server:

| Option | Variables |
|---|---|
| Server and database | `PGHOST`, `PGDATABASE`, and `PGUSER` are required for an env-only connection. `PGPORT` defaults to 5432. |
| Connection and session options | `PGCONNECT_TIMEOUT` in seconds and `PGOPTIONS`, for example `-c statement_timeout=30s -c lock_timeout=5s`. Session options affect every connection, including schema initialization. |
| Password | `PGPASSWORD` or `PGPASSFILE` for a password file. |
| TLS | `PGSSLMODE`, `PGSSLROOTCERT`, `PGSSLCERT`, and `PGSSLKEY`. Mount referenced files into the container and make them readable by Camp. |
| Observability and host selection | `PGAPPNAME` and `PGTARGETSESSIONATTRS`. For multiple hosts, set `PGHOST` to a comma-separated list and use `read-write` to select a writable server. |

An explicit `CAMP_DATABASE_URL` takes priority over a stored URL. If either URL
is present, pgx uses environment variables as defaults for values absent from
the URL. For example, put the password in `PGPASSWORD` and pass a URL with
`?default_query_exec_mode=exec` for a proxy that cannot handle pgx's default
prepared statement cache. PostgreSQL startup parameters such as
`statement_timeout` and `lock_timeout` can also be supplied as URL parameters
where the server or proxy accepts them. Confirm proxy compatibility before
routing production traffic through it.

## Tune the connection pools

Camp runs two Go `database/sql` pools with the pgx driver, one for control data
and one for search. The following variables configure **each** pool. Set them in
the same env file for Compose or in the environment of the native server.

| Variable | Default | Effect |
|---|---|---|
| `CAMP_DATABASE_MAX_OPEN_CONNS` | `8` | Maximum open connections, at least 1. |
| `CAMP_DATABASE_MAX_IDLE_CONNS` | `2` or the open limit, whichever is lower | Maximum idle connections. Use `0` to keep none. Must be at most the open limit. |
| `CAMP_DATABASE_CONN_MAX_LIFETIME` | `30m` | Maximum reuse lifetime. Use `0` for no lifetime limit. |
| `CAMP_DATABASE_CONN_MAX_IDLE_TIME` | `0` | Maximum idle time. Use `0` for no idle time limit. |

For a budget of eight connections per running Camp instance, set
`CAMP_DATABASE_MAX_OPEN_CONNS=4`. Reserve additional connections for other
clients and any separate Camp maintenance processes. Duration values use Go
syntax such as `90s` or `30m`. Restart Camp after changing these settings.

Camp uses the positive pgx connection timeout for both dialing and the initial
ping. An unset or zero value uses ten seconds. Schema initialization has a
separate 30-second deadline. The `pool_*` URL options belong to
pgxpool and do not configure Camp's `database/sql` pools.

## Run Camp with an external database

For a fresh installation with the published image, run setup once and then
start the service from the same checkout.

```bash
docker compose --env-file .env -f examples/compose/local.yaml run --rm camp setup
docker compose --env-file .env -f examples/compose/local.yaml up -d
```

For S3 document storage, use `examples/compose/s3.yaml` in both commands and
configure the bucket as described in [S3 document storage](S3.md). Both
examples pass the database variables to setup and to the running server.

### Build Camp from source

The source-built configurations at the checkout root use `init-and-serve`.
Set `CAMP_ADMIN_TOKEN` to a strong random token in the env file before running
`docker compose --env-file .env up -d --build`. For the bundled MinIO example,
add `-f docker-compose.s3.yml` to that command and set `CAMP_S3_SECRET_KEY`.

## Run Camp and PostgreSQL together

For a local development stack, use `examples/compose/postgres.yaml`. Set
`CAMP_POSTGRES_PASSWORD` in the env file. Compose supplies the same password
to both services and configures Camp to connect to `postgres:5432` as `camp`
in database `camp`.

This example uses the Compose network for database traffic. Build the Camp
image before setup.

```bash
docker compose --env-file .env -f examples/compose/postgres.yaml build camp
docker compose --env-file .env -f examples/compose/postgres.yaml run --rm camp setup
docker compose --env-file .env -f examples/compose/postgres.yaml up -d
```

## Migrate from SQLite

For an existing SQLite installation, complete the
[offline control data migration](DEVELOPMENT.md#move-an-existing-sqlite-installation)
before starting the service with PostgreSQL settings. Camp rebuilds the search
index from the configured document store.

## Verify the connection

Once Camp starts, check readiness with
`curl -fsS http://127.0.0.1:8090/ready`. If setup or startup fails, check the
database host, port, TLS settings, and permissions from the Camp container.
Back up the control database separately from workspace archives.

For native setup and credential storage, see
[database selection](DEVELOPMENT.md#database-selection).

To forward another pgx-supported variable through Compose, add it to the
`camp` service's `environment` in a Compose override, using the same
[override pattern as for S3](S3.md#pass-another-sdk-environment-setting).
