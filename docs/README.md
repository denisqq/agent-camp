# Documentation

## Public guides

These guides build the [Read the Docs site](https://agent-camp.readthedocs.io/en/latest/).

| Document | Read it for |
|---|---|
| [Get started](GETTING-STARTED.md) | Install Camp and open a workspace in your agent. |
| [Share context between Claude Code and Codex](SHARE-CONTEXT.md) | Connect tools to one MCP workspace and continue from a verified handoff. |
| [Connect another device](CONNECT.md) | Open registration, invitations, and saved connections. |
| [Agent clients](CLIENTS.md) | Supported clients, generic MCP, and integration links. |
| [Work with a Camp space](AGENT-WORKFLOW.md) | Browse the workspace tree and leave a handoff. |
| [Superpowers integration](integrations/SUPERPOWERS.md) | Read decisions and save designs, plans, and checkpoints from Superpowers. |
| [Herdr integration](integrations/HERDR.md) | Install the Herdr mod, review documents, and choose a workspace for new agents. |
| [Operate a Camp server](OPERATIONS.md) | Deployment, storage, health, backup, and recovery. |
| [Local document storage](LOCAL-STORAGE.md) | Local data paths and persistent Docker volumes. |
| [S3 document storage](S3.md) | Bucket, API endpoint, credentials, and Compose setup. |
| [SQLite control database](SQLITE.md) | Default database, file paths, and recovery. |
| [PostgreSQL control database](POSTGRESQL.md) | Database connection, Compose setup, and migration from SQLite. |
| [Manage device access](SERVER-ACCESS.md) | Invite devices and enable open registration. |
| [Command-line reference](CLI.md) | Client and server commands. |
| [MCP, HTTP, and the SDK](API.md) | Protocol tools, workspace SDK, and HTTP endpoints. |
| [Document model](MODEL.md) | Spaces, documents, access, discussions, history, and concurrency. |
| [Architecture](ARCHITECTURE.md) | Components, storage boundaries, and the path of a run. |
| [Configuration and administration](DEVELOPMENT.md) | Server settings, team access and database migration. |
| [Release channels and installation recovery](RELEASING.md) | Published versions, installed files and credentials. |

## Repository guides

| Document | Read it for |
|---|---|
| [Development](internal/DEVELOPMENT.md) | Local checks, runtime integration and database tests. |
| [Implementation boundaries](internal/ARCHITECTURE.md) | SQL storage and onboarding internals. |
| [Release procedure](internal/RELEASING.md) | Candidate validation, publisher setup and release steps. |
| [Repository indexing](internal/INDEXING.md) | Trail-code setup and source navigation. |
| [Evaluations](evaluations/) | Reproducible checks, measurements and known limitations. |
| [Agent guide](../AGENTS.md) | Repository map, commands, and required invariants. |
| [Contributing](../CONTRIBUTING.md) | Workflow and review expectations. |

## Superpowers design and implementation plans

See the [workflow artifact index](superpowers/README.md) for status and layout.

- [Deployment and agent onboarding](superpowers/specs/2026-11-05-agent-camp-onboarding-design.md) — proposed local installation,
  Docker/VM operation, client integration, and default agent behavior.

- [Setup implementation plan](superpowers/plans/2026-11-05-agent-camp-onboarding.md) — staged work, interfaces,
  regression coverage, and acceptance checks for the agreed product scope.

- [Superpowers integration](../integrations/superpowers/README.md): local source patches and setup.
- [Superpowers evaluation](evaluations/superpowers-integration.md): verified behavior and remaining checks.

- [Interactive setup](superpowers/specs/2026-12-03-interactive-setup-design.md): Bubble Tea installation and repeat-configuration flow.

- [Interactive setup evaluation](evaluations/interactive-setup.md): terminal, source-install and automation checks.
