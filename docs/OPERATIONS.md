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

Camp uses SQLite by default. To use an existing PostgreSQL 16+ server for
control data and search, create a database for this Camp installation. Give the
Camp role permission to create schemas, tables, and indexes in that database.
Put the connection settings in a private env file such as `.env` in the
checkout root.

```dotenv
CAMP_DATABASE_DRIVER=postgres
CAMP_DATABASE_URL=postgresql://camp:URL_ENCODED_PASSWORD@db.example.org:5432/camp?sslmode=verify-full
```

Use a database address reachable from the Camp container and percent-encode
reserved characters in the password. With `sslmode=verify-full`, the container
needs a trusted CA and the database hostname must match its certificate. Keep
the env file out of version control.

For a fresh installation with the published image, run setup once and then
start the service from the same checkout.

```bash
docker compose --env-file .env -f examples/compose/local.yaml run --rm camp setup
docker compose --env-file .env -f examples/compose/local.yaml up -d
```

For S3 document storage, use `examples/compose/s3.yaml` in both commands and
also set `CAMP_S3_ENDPOINT`, `CAMP_S3_BUCKET`, `CAMP_S3_ACCESS_KEY`, and
`CAMP_S3_SECRET_KEY` for an existing bucket. Both examples pass the database
variables to setup and to the running server.

The source-built configurations at the checkout root use `init-and-serve`.
Set `CAMP_ADMIN_TOKEN` to a strong random token in the env file before running
`docker compose --env-file .env up -d --build`. For the bundled MinIO example,
add `-f docker-compose.s3.yml` to that command and set `CAMP_S3_SECRET_KEY`.

To run PostgreSQL alongside Camp, use `examples/compose/postgres.yaml`. Set
`CAMP_POSTGRES_PASSWORD` and supply a matching `CAMP_DATABASE_URL` using host
`postgres`, port `5432`, and database and user `camp`. The Compose file sets
`CAMP_DATABASE_DRIVER=postgres`. Build the Camp image before setup.

```bash
docker compose --env-file .env -f examples/compose/postgres.yaml build camp
docker compose --env-file .env -f examples/compose/postgres.yaml run --rm camp setup
docker compose --env-file .env -f examples/compose/postgres.yaml up -d
```

For an existing SQLite installation, complete the
[offline control data migration](DEVELOPMENT.md#move-an-existing-sqlite-installation)
before starting the service with PostgreSQL settings. Camp rebuilds the search
index from the configured document store.

## Storage and recovery

Document content, revisions, and the workspace tree live in the configured
directory or S3-compatible bucket. SQLite or PostgreSQL holds control data and the
search projection. See [database selection](DEVELOPMENT.md#database-selection)
for configuration and migration.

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

The [release guide](RELEASING.md) covers the native packages, runtime archives,
container builds, and release verification.
