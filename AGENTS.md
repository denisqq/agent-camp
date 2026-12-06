# AGENTS.md — working guide for coding agents

agent-camp is a workspace engine for teams of AI agents: a shared, versioned,
transactional document store behind MCP (`map`/`start`/`run`) and HTTP `/v1`.
Read [README.md](README.md) for positioning and [docs/MODEL.md](docs/MODEL.md)
for the logical model before changing semantics.

## Start here

1. Read [README.md](README.md) for the product and [docs/README.md](docs/README.md)
   for documentation navigation.
2. Read [docs/MODEL.md](docs/MODEL.md) before changing behavior and
   [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for component boundaries.
3. Use Trail-code's `trail_repo_map`, `trail_find_code`, and `trail_trace_calls`
   when its MCP server is available. Build the local source index with
   `just code-index`; see [docs/internal/INDEXING.md](docs/internal/INDEXING.md). Use `rg` for exact
   text, Markdown, and configuration. The index is navigation, not authority.
4. Read the relevant code and tests, preserve the invariants below, and run the
   required checks. See [CONTRIBUTING.md](CONTRIBUTING.md) for the workflow.

## Where documentation belongs

Use [the documentation index](docs/README.md) to find the existing guide for the reader's task.

| Reader and purpose | Destination |
|---|---|
| A Camp user, operator or integration author needs to install, configure, recover or use a shipped feature | A public guide in `docs/`. Read the Docs and the GitHub Pages mirror build the same Docusaurus sources. |
| A contributor needs to build, test, understand implementation boundaries or publish Camp | `docs/internal/`. Put measurements, acceptance results and reproduction notes in `docs/evaluations/`. |
| A contributor is designing or implementing a change with Superpowers | `docs/superpowers/specs/` for designs and `docs/superpowers/plans/` for implementation plans. Instructions for *using* the shipped Superpowers integration belong in the public client guide. |

For a new public page, add its filename to `docs.include` in
[the site configuration](website/docusaurus.config.mjs), place it in
[the sidebar](website/sidebars.mjs), update the documentation index, and run
`npm --prefix website run build`. Keep published slugs and section links stable
when splitting a guide. The index, contributor guides, evaluations and workflow
artifacts stay in Git. These repository-only locations are publicly readable.

## Commands

```bash
go build ./...                     # must pass always
go test -count=1 ./...             # unit + concurrency suites
go test -race -count=1 ./...       # required before commits touching store/sessions/runner
go vet ./...
go build -o /tmp/camp ./camp-cli/cmd/camp
go build -o /tmp/camp-server ./camp-server/cmd/camp-server
/tmp/camp setup && /tmp/camp doctor --write # from checkout with runner installed
docker build -t agent-camp .       # when touching Dockerfile or runner deps
just <recipe>                      # see justfile
```

## Map

| Path | What lives here |
|---|---|
| `camp-cli/` | the camp client (cobra): setup/register/bridge/doctor/connect, status/up/down; `clients/` client-integration adapters, `guide/` embedded workflow skill, `cmd/camp/` binary entry |
| `camp-server/` | the server tree: `runtime/` (engine wiring: serve/mcp/index/bootstrap), engine packages (`camp` store/sessions/broker, `api` HTTP+MCP, `control` SQLite/PostgreSQL, `filestore`/`objectstore`, `index`, `runner`, `tree`), `cmd/camp-server/` binary entry |
| `installer/` | installer: `setup` (onboarding orchestration), `profiles` (named server connections), `localservice` (child camp-server management), `runtimepack` (verified server runtime packs), `npm/` launcher |
| `internal/config`, `internal/credstore` | shared by both binaries: camp.json loader, private credential store |
| `runner/camp_runner.py` | the sandbox: Monty process + `camp_sdk` exposed to agent code |
| `plugins/`, `.claude-plugin/` | Claude Code plugin marketplace payload |
| `docs/MODEL.md`, `docs/ARCHITECTURE.md` | logical model; C1–C3 diagrams and the space concept |
| `installer/npm/` | npm wrapper (downloads release binaries) |
| `.mcp.json`, `.cursor/mcp.json`, `.codex/config.toml` | pinned Trail-code MCP settings for source navigation |
| `docs/internal/INDEXING.md`, `docs/internal/DEVELOPMENT.md` | local code index, runtime tests, and development setup |

Dependency direction: `camp-cli` imports only `installer/*` and the shared
`internal/config` + `internal/credstore` + `internal/buildinfo` — never the engine; `camp-server`
imports the engine and `internal/credstore` — never `camp-cli`. Keep it
that way (`go list -deps` is the check).

## Invariants — do not break without explicit user approval

1. **CAS acceptance**: a changeset becomes visible only through the
   conditional `HEAD` write in `internal/camp/store.go` Commit. Never publish
   revisions outside it.
2. **Idempotency**: replaying the same operation id with identical code
   returns the original receipt and never re-executes or double-writes.
   Fingerprint = sdk version + token hash + code + dry-run.
3. **Atomicity**: a run's staging either fully commits as one changeset in one
   space or is discarded (failure, timeout, invalid result, dependency loss).
4. **Ordering**: `orderRevisions` applies path-vacating revisions (delete,
   move-away) before occupants; swaps cycle → explicit conflict. If you touch
   Commit, the changeset tests in `changeset_test.go` must still pass.
4a. **Optimistic concurrency**: a HEAD advance alone never rejects a changeset —
   `checkRebase` must keep fencing exactly these cases: same-record parent
   mismatch, structural change (path/deleted) of a read dependency, effective
   ACL change on any involved path, and shared-view source changes. Disjoint
   write sets rebase over unrelated commits (`concurrent_test.go` locks this).
5. **Access fails closed**: unknown/invalid access metadata means denied, not
   open. Space owner/admin always pass; shared spaces have fixed policy.
6. **Control plane ≠ memory**: tokens/sessions/receipts live in
   the control database (SQLite or PostgreSQL) and must never appear in workspace backups
   (`backup.go` walks space roots only).
7. **One format, two modes**: filestore and S3 share the key layout and
   conditional-write contract; anything written into one must be expressible
   in the other.
8. **Sandbox boundary**: agent code only sees `camp_sdk` through Monty host
   callbacks; no host FS/env/network reaches user code. Changes to
   `runner/camp_runner.py` method exposure are security-sensitive.
9. **Search honesty**: results always carry snapshot/watermark/coverage;
   truncation must be reported, never presented as completeness.

## Conventions

- Go: stdlib-first, no new dependencies without need (cobra is the one
  CLI dependency, used by both binaries); errors are the package sentinels
  (`ErrNotFound/ErrConflict/ErrDenied/ErrInvalid`).
- Tests sit next to code; adversarial scenarios (conflict races, revocation,
  poison records) are written as tests, not comments.
- Adding an SDK method = four pieces: broker `case` in `internal/camp`,
  Python method in `runner/camp_runner.py`, entry in `SDKHelp`, and a test
  that exercises it through `Broker.Call`. Keep help and behavior in sync.
- Docs that describe behavior (README, docs/MODEL.md) must be updated in the
  same commit as the behavior change.
- Use Camp names for packages, SDK imports (`camp_sdk`), and environment variables
  (`CAMP_*`). Preserve the historical `brain-curator` ACL subject until a stored
  permissions migration is explicitly approved; see `docs/internal/DEVELOPMENT.md`.
- Commits: `feat|fix|docs|refactor|test: summary` — imperative, one line.

## Before you finish

Run the full check chain (`build`, `test`, `race` if concurrency-adjacent,
`vet`); rebuild the docker image if runner/Dockerfile changed; if you changed
the SDK surface, run a live smoke: `camp init` → `token` → `serve` →
`start`+`run` with `from camp_sdk import camp` writing one document.

## Ask the user first

Releasing (git tag / npm publish), changing the on-disk key layout, weakening
or removing any invariant above, new runtime dependencies.
