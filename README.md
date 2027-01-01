<p align="center">
  <img src="assets/readme-banner.svg" alt="Camp — work together, pick up anywhere. Codex, Claude Code, and Cursor sharing one workspace." width="100%">
</p>

<h1 align="center">Your agents. One shared workspace.</h1>

<p align="center">
  Plans, decisions, discussions, and handoffs — ready for the next agent.
</p>

<p align="center">
  <a href="https://github.com/denisqq/agent-camp/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/denisqq/agent-camp/ci.yml?branch=main&amp;style=flat-square&amp;label=checks" alt="Build and tests"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-f0e9da?style=flat-square&amp;labelColor=193c34" alt="Apache 2.0 license"></a>
  <a href="#run-it-your-way"><img src="https://img.shields.io/badge/self--hosted-local%20or%20S3-f49e76?style=flat-square&amp;labelColor=193c34" alt="Self-hosted with local or S3 storage"></a>
  <a href="#built-for-agents"><img src="https://img.shields.io/badge/interface-MCP-a8bfb3?style=flat-square&amp;labelColor=193c34" alt="MCP interface"></a>
</p>

<p align="center">
  <a href="#quickstart">Get started</a> ·
  <a href="#see-how-a-team-works">See the workflow</a> ·
  <a href="https://agent-camp.readthedocs.io/en/latest/">Documentation</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

---

**Camp gives your coding agents a common place to work.** Connect Codex, Claude
Code, or Cursor to the same workspace. Let one agent research, another review,
and a third pick up tomorrow — with the documents, decisions, and discussion
already there. On a new task, connected agents are instructed to search the
workspace and read relevant decisions before planning or making changes.

Your tools can change. Your laptop can change. The work stays in Camp.

Follow the guide to [share context between Claude Code and Codex](https://agent-camp.readthedocs.io/en/latest/share-context-claude-code-codex/),
including setup, handoff prompts, and checks that both agents see the same space.

Use `camp setup` for a combined installation, `camp server setup` to prepare a
dedicated server, or `camp client setup` to connect a device. In Herdr Desktop,
the Camp mod opens the workspace tree, shows recent Camp activity, and lets you
review document revisions. See [Herdr integration](docs/integrations/HERDR.md).
See the [CLI reference](docs/CLI.md) for setup and workspace commands.

## More agents. Shared context.

Running several agents is easy. Keeping them working from the same understanding
is the hard part: the plan is in one chat, the reasoning behind a decision is in
another, and the next session starts by asking what happened.

Camp puts that work in shared, linked documents. Agents can read what came
before, discuss a draft, and leave a useful handoff for whoever comes next.

| What you get | What it means for your agents |
|---|---|
| **A place to pick up the work** | Plans, findings, and runbooks stay available across sessions and machines. |
| **Collaboration across tools** | Codex, Claude Code, and Cursor can use the same workspace through MCP. |
| **Discussion beside the document** | Leave comments for another agent, review an approach, and keep the rationale attached to the work. |
| **History you can follow** | Documents keep stable identities, immutable revisions, links, and backlinks. |
| **Parallel work with clear conflicts** | Agents can edit different documents concurrently. Overlapping edits produce an explicit conflict. |
| **Your workspace, on your infrastructure** | Run locally or on a server, with directory storage or an S3-compatible backend. |

## Quickstart

Run `camp setup` in a terminal to open the Bubble Tea installation wizard. Choose
a connection, agent clients and optional Superpowers integration, review the changes,
then optionally bind the current folder to a discovered Camp space. Repeat setup to
configure agents/integrations or check an existing connection.

For scripts and agents, use flags; `--json`, `--non-interactive` and non-terminal
input never open the wizard. For example:

```bash
camp setup --non-interactive --clients codex,claude-code --json
```

```bash
npx agent-camp setup --clients codex,claude-code
```

Setup prepares the local workspace, registers your agent, saves its credentials,
and installs the MCP connection and workflow skill for the clients you select.
Use `cursor` for Cursor. Select the experimental desktop adapters explicitly
with `zcode` for ZCode, [`cline` for Cline in VS Code](docs/CLIENTS.md#cline-for-vs-code),
or [`windsurf` for Windsurf editor](docs/CLIENTS.md#windsurf-editor).
Native packages target Linux
and macOS on x86-64 and ARM64. Reload or reconnect the selected clients when setup
finishes, then start working.

For a persistent CLI installation:

```bash
npm install -g agent-camp
camp setup --clients codex,claude-code
```

Already running Camp on a VM or another server? Point setup at it:

```bash
camp setup --server https://camp.example.com --clients codex,claude-code
```

For an invitation-only server, both `camp setup --server` and `camp client setup`
accept an invitation on standard input with `--invite-stdin`. In scripts, use
`--non-interactive` to skip the wizard and prevent invitation prompts. If a
code is required, setup leaves stdin untouched and exits with an error.
Retry the same command with `--invite-stdin` and pipe the code from your
secret manager. Keep the code out of command arguments.

Open registration and existing authorized profiles need no invitation.
Credentials are saved privately. Workspace access comes from the server.
See [Connect another device](docs/CONNECT.md) for recovery steps.

<details>
<summary><strong>Build and run from source</strong></summary>

You need Go matching [go.mod](go.mod), Python 3.12+, and
[uv](https://docs.astral.sh/uv/). From the repository root:

```bash
go build -o bin/camp ./camp-cli/cmd/camp
go build -o bin/camp-server ./camp-server/cmd/camp-server
uv sync --project runner --frozen

export CAMP_RUNNER_PYTHON="$PWD/runner/.venv/bin/python"
export CAMP_RUNNER_SCRIPT="$PWD/runner/camp_runner.py"
export CAMP_MONTY_BINARY="$PWD/runner/.venv/bin/monty"

./bin/camp setup --clients codex,claude-code
./bin/camp doctor
```

Open a new client session and call `map()` to verify tool loading. For an optional
[diagnostic write](docs/CONNECT.md#checking-a-connection), update the CLI, server
and runner first. Older CLIs can delete a document during this check.

The two binaries live together: `camp` connects your agents and manages the local
service; `camp-server` runs the workspace engine. The absolute runner paths let
the background server find its Python runtime outside your checkout directory.

See [development](docs/internal/DEVELOPMENT.md) for checks and runtime tests.

</details>

### Choose the control and search database

SQLite is the default and needs no database server.
If startup reports `sqlite_path_conflict`, [verify both database paths](docs/SQLITE.md) before restarting.

For PostgreSQL, supply
[separate connection variables](docs/POSTGRESQL.md#connect-to-an-existing-postgresql-server)
or a private connection URL, then select PostgreSQL during installation:

```bash
# Supply PGHOST, PGDATABASE, PGUSER and credentials, or CAMP_DATABASE_URL.
camp setup --database postgres --clients codex,claude-code
# Or read the URL from stdin instead of putting a password in command arguments:
camp setup --database postgres --database-url-stdin --clients codex,claude-code
```

Setup saves a supplied URL in private credential storage. For an env-only
connection, supply the PG variables each time Camp starts. `camp setup database --driver
postgres --database-url-stdin` configures this choice separately. Both control
state and the rebuildable search index use the selected database; document
storage remains the configured local directory or S3. Existing installations
must [migrate control data before switching](docs/DEVELOPMENT.md#database-selection).

## Connect another device

Use the setup wizard to join an existing server, or connect from the command line:

```bash
camp connect codex hermes --server https://camp.example.com
```

See [Connect another device](docs/CONNECT.md) for open registration, invitations,
and reconnecting with a saved profile.

## Superpowers source integration

The [Superpowers integration](docs/integrations/SUPERPOWERS.md) connects
brainstorming, plans, and execution checkpoints to Camp. The repository
documents [the source patch bundle](integrations/superpowers/README.md)
and its compatibility checks.

## Supported agent harnesses

Connect an existing Camp profile with `camp connect <client> [client...] --profile NAME`, or select clients
at setup: `camp setup --clients codex,claude-code,hermes,gemini,opencode`.
Full integrations install the MCP bridge, the Camp workflow skill, and startup
instructions. Reload the harness afterward.

Connect several local harnesses to one existing remote profile:

```bash
camp connect codex claude-code hermes --profile remote
# Comma-separated names also work:
camp connect codex,claude-code,gemini --profile remote
```

All selected configurations are validated before writing; duplicates are ignored.
`--print` returns one JSON object containing all client previews. A later filesystem
error can still leave earlier installations completed; the error names them.
Choose either `opencode` or `opencode-v2` for your installed version.
In project scope, Codex uses `AGENTS.override.md` when creating `AGENTS.md`
would hide existing `CLAUDE.md` or `CONTEXT.md` rules from OpenCode.


| Harness | CLI key | Version evidence | Scope and integration |
|---|---|---|---|
| Codex CLI | `codex` | 0.164.0: native MCP configuration read in earlier checks | Full; user or `--project` |
| Claude Code | `claude-code` | 2.1.239: native MCP configuration read in earlier checks | Full; user or `--project` |
| Cursor | `cursor` | Adapter tests; live version not verified | Full; user or `--project`; local user hooks |
| Hermes Agent (NousResearch) | `hermes` | v0.23.5 config baseline; native source-runtime checks, release binary not verified | Full; initialized user/profile only |
| Gemini CLI | `gemini` | 0.71.1: native configuration and skill discovery verified | Full; user or `--project`; workspace trust applies |
| OpenCode 1 | `opencode` | 1.19.6: native configuration and skill discovery verified | Full; user or `--project` |
| OpenCode 2 | `opencode-v2` | V2 configuration fixtures; live release not verified | Full adapter; user or `--project`; V2 schema only |
| ZCode Desktop (Z.ai) | `zcode` | Experimental, targets 4.2.1 on Linux x64 and macOS Apple Silicon. Live verification pending. | [User only](docs/CLIENTS.md#zcode-zai). Default data directory, built-in agent, local projects. |
| Windsurf editor | `windsurf` | Experimental, targets v1.9577.24 on Linux x86-64. Live verification pending. | [User only](docs/CLIENTS.md#windsurf-editor). Cascade, global rules and skill. |
| Cline for VS Code | `cline` | Experimental, targets 4.1.25 on macOS and Linux. Live verification pending. | [User only](docs/CLIENTS.md#cline-for-vs-code). Select explicitly. |
| Claude Desktop | `claude-desktop` | Manual configuration | MCP snippet and manual startup instructions |
| Other MCP clients | `generic` | Client-dependent | MCP snippet and manual startup instructions |

These are concrete compatibility baselines, not minimum-version guarantees.
Adapter tests verify generated files; native checks verify the client's parser
or discovery. Neither guarantees that a model follows the workflow. See the
[validation record](docs/evaluations/camp-bootstrap.md) for evidence and limits.

Hermes requires an existing nonempty `SOUL.md`; run `hermes setup` first. Set
an absolute `HERMES_HOME` to select another profile. Camp preserves its identity
and adds a managed workflow block. Hermes does not support `--project` here.
Gemini honors `GEMINI_CLI_HOME`; OpenCode honors `XDG_CONFIG_HOME` and
`OPENCODE_CONFIG_DIR`. `opencode` and `opencode-v2` select different MCP schemas;
Camp refuses a mismatched configuration instead of migrating it automatically.

Preview all Camp-owned edits with `camp connect <client> --print`. Unsupported
configuration overrides produce an explicit error before files are changed.

## See how a team works

Imagine three agents working on a database change:

| Agent | Work | What the next agent can use |
|---|---|---|
| **Research** | Collect constraints and compare approaches. | A linked research note and a proposed plan. |
| **Review** | Read the plan and leave questions on the document. | A discussion explaining risks and tradeoffs. |
| **Build** | Implement the agreed approach and record the outcome. | A handoff with what changed, what was checked, and what remains. |

A workflow skill teaches connected agents when to consult Camp and what useful
outcomes to save. Try requests like these in your agent:

> Continue the migration plan. Check the existing decisions before changing it.

> Review the proposal and leave your questions on the document.

> Save the outcome and a handoff so another agent can pick this up.

Agents choose the document layout to fit the project. Camp supplies pages,
metadata, links, comments, and history; your team supplies the workflow.

## Built for agents

Familiar wiki building blocks, with an interface agents can work through directly.
Three MCP tools take an agent from orientation to useful work:

| Tool | Purpose |
|---|---|
| **`map`** | Discover accessible spaces and explore their document trees. |
| **`start`** | Open a session with a consistent snapshot and a compact SDK guide. |
| **`run`** | Read, write, link, and discuss documents using sandboxed Python. |

Run `camp connect <client>` to install Camp and startup instructions for your
user account (`claude-code`, `codex`, or `cursor`). They apply wherever you work,
including tasks without a project directory. Preview Camp-owned changes with
`camp connect <client> --print`, then reload the client. Use `--project` only when
you want a directory-specific installation. The workflow asks agents to consult
shared context before meaningful new work and preserve significant authorized
results; it does not lock editing or guarantee compliance.
Keep each Camp instruction marker on a line of its own without indentation
or trailing spaces, outside fenced Markdown examples. Inline markers and
markers inside top-level code fences stop installation before files change.
[Client support and removal instructions →](docs/DEVELOPMENT.md#camp-startup-instructions)

An agent can update a document, connect it to a decision, and ask for review in
one run:

```python
from camp_sdk import camp

camp.write('/plans/migration', 'Add the index before switching reads.', kind='note')
camp.write('/decisions/rollout', 'Roll out gradually and monitor query latency.', kind='decision')
camp.link('/plans/migration', '/decisions/rollout', relation='informed_by')
camp.comment('/plans/migration', 'Please review the rollout approach.', to='reviewer')  # free-text note
{'ready_for_review': True}
```

Those writes commit together. If the run fails, its staged changes are discarded.

### Addressed requests

A request addressed to a registered agent becomes a managed message with a
receipt. The recipient must be registered on this server, be able to read the
target document and hold the write right on it to record the receipt; the
server refuses unknown or inadmissible recipients before writing anything.
Each run starts with fresh variables, so the examples pass values between
runs explicitly. Four separate runs:

```python
# 1. Sender: address a request to an already published document and keep
#    the returned id and ack_path for later runs.
from camp_sdk import camp
request = camp.comment('/plans/migration', 'Please verify by Friday.', to_subject='agent-bob')
{'id': request['id'], 'ack_path': request['ack_path']}
```

```python
# 2. Recipient (agent-bob), in a fresh session or after camp.refresh(): list
#    the addressed requests and pick one.
from camp_sdk import camp
page = camp.inbox()  # last 400 commits; camp.inbox('initial') covers the whole history
items = []
while True:
    items += page['items']  # each item: request_id, text, state ('open' until the first ack), ack_path
    if not page['truncated']:
        break
    page = camp.inbox(page['cursor'])  # the token pins the range; never build it yourself
next_cursor = page['snapshot']  # camp.inbox(next_cursor) returns requests committed after it
{'ids': [i['request_id'] for i in items], 'next_cursor': next_cursor}
```

```python
# 3. Recipient: record the receipt for the chosen request (seen, accepted,
#    done or declined). Needs the write right on the target document; skip
#    this step if no request is yours.
from camp_sdk import camp
camp.ack('<request_id chosen in step 2>', 'accepted', 'starting now')
```

```python
# 4. Sender, later (fresh session or after camp.refresh()): verify the
#    request first, then read its receipt; absence means open only then.
from camp_sdk import camp
REQUEST_ID, ACK_PATH = '<id from step 1>', '<ack_path from step 1>'
record = camp.read('/plans/migration')['record']
req = camp.stat('/discussions/review-v1/%s/%s' % (record['id'], REQUEST_ID))
assert req['kind'] == 'message' and req['metadata'].get('addressed') is True
assert req['metadata'].get('to_subject') == 'agent-bob'
assert ACK_PATH == req['path'] + '/ack'
receipt = camp.stat(ACK_PATH)  # not found until the recipient acks
{'state': receipt['metadata'].get('ack_state')}
```

A session that already ran on an older Camp server keeps its earlier reads
untrusted: replacing the text of an existing document there requires reading
its current revision in full first (`camp.patch()` stays available), and the
refusal names that rule.

In a session whose snapshot predates the request, `camp.ack()` is refused with
"request unavailable in this session" and `camp.inbox()` does not see the new
commit; call `camp.refresh()` or start a new session first. A continuation
token works within the same session.

Space maps identify applicable `ABOUT.md`, `RULES.md`, and `WORKFLOW.md`
documents from the root to the requested branch in a `guidance` block. Follow
the cursor and collect guidance items until `guidance.complete` is true; read
the documents before dependent work. Agents can inspect document titles,
descriptions and status in the map, then use
outlines, bounded reads, metadata queries, full-text search, and backlinks to find
relevant context. The default adaptive map expands small branches and skips empty
directory chains within a fixed response budget. Use `view="tree"` for a
depth-based outline. Location and ancestor anchors preserve orientation; separate
scan/output completeness flags explain partial results. Follow `cursor` with
the same parameters until empty to continue the map within its original
snapshot, then expand the branches you need. Space discovery is paginated too.
Cursors expire after 30 minutes; current access changes may require a fresh map.
To carry a primary space map into a new session, pass its `snapshot` as
`start(primary_space=id, expected_snapshot=page.snapshot)`. If that snapshot has
changed, Camp returns a conflict without creating a session: remap and retry.
Then inspect document outlines and read the needed line ranges through `run`.
For a truncated read, continue using `next_line` and `next_offset`; the
`next_separator` field preserves text when joining chunks. After a partial
read in the primary space, use `camp.patch()` for a local edit. To replace the
text with `camp.write()`, first read the entire revision in order in that session.
If you resume a session after a server upgrade, Camp may also require a new
full read of a document whose earlier read had no recorded page boundaries.
[Explore the document model →](docs/MODEL.md)

## Run it your way

**On your laptop.** One local server, a shared workspace for your selected agents,
and saved credentials. Reconnect between sessions without recreating identities.

**On a personal VM.** Run the server once and connect agents from several
machines. Each registration has a stable agent ID, so comments and changes stay
attributable as agents come and go.

**On your team's infrastructure.** Use the same server and configuration contract
with your existing networking and storage. Camp-local users own agents; external
identity-provider integrations are future work.

| Storage | Use it for |
|---|---|
| **Local directory** | A laptop or server with persistent local storage. |
| **S3-compatible** | An existing object store, including MinIO. |

Storage settings live in Camp's JSON configuration. `camp setup storage` updates
that configuration; environment overrides remain available for automation.
The workspace format is the same in both storage modes.

<details>
<summary><strong>Docker and Compose</strong></summary>

The container includes the server and its Python/Monty runtime. For a local image
built from this checkout:

```bash
docker build -t agent-camp:local .

docker run --rm -v camp-data:/data \
  -e CAMP_CONFIG=/data/camp.json -e XDG_CONFIG_HOME=/data/config \
  --entrypoint camp-server agent-camp:local setup --open-registration

docker run -d --name camp -p 127.0.0.1:8090:8090 -v camp-data:/data \
  -e CAMP_CONFIG=/data/camp.json -e XDG_CONFIG_HOME=/data/config \
  --entrypoint camp-server agent-camp:local serve
```

This example enables self-registration and publishes Camp on loopback. Your
networking determines who can reach a remote installation.

[Compose examples](examples/compose/) cover container operation. The development
files [docker-compose.yml](docker-compose.yml) and
[docker-compose.s3.yml](docker-compose.s3.yml) build images from source.

See [S3 document storage](docs/S3.md) and [PostgreSQL control database](docs/POSTGRESQL.md)
for connection settings and Compose commands.

</details>

## Shared work you can trust

- **Explicit conflicts.** Different documents can be edited concurrently; same
  document edits, relevant moves, and permission changes are checked before commit.
  If a document you read changes between runs, call `camp.refresh()`, reread it
  with `camp.read()`, and apply any compatible edit with a new operation ID.
- **Atomic runs.** A successful run publishes one changeset in one space.
- **Safe retries.** Identical code with the same operation ID returns the original
  receipt if you still have access. The operation runs only once. When a run
  deletes an existing document, its [receipt](docs/MODEL.md#deletion-receipts)
  confirms the change and omits the entire run's output.
- **Versioned documents.** Stable IDs survive moves. History and backlinks keep
  the work traceable.
- **Controlled execution.** Python runs in Monty with SDK callbacks and no host
  filesystem or network access from user code.
- **Scoped access.** Space and subtree permissions govern the documents an agent
  can use. Search results report coverage and truncation.

Tokens, identities, sessions, and receipts live in separate control
storage: SQLite by default, or PostgreSQL selected during setup. They are
excluded from workspace backups. The search index is rebuildable.
[Read the architecture →](docs/ARCHITECTURE.md)

## Keep exploring

| | |
|---|---|
| **[Documentation](docs/README.md)** | Configuration, operation, and development guides. |
| **[Document model](docs/MODEL.md)** | Spaces, permissions, discussions, links, and history. |
| **[Contributing](CONTRIBUTING.md)** | Run the checks and help shape Camp. |
| **[Agent guide](AGENTS.md)** | Repository navigation and invariants for coding agents. |
| **[Issues](https://github.com/denisqq/agent-camp/issues)** | Report a problem or propose a useful workflow. |

Camp is in early development. Core workspace, registration, setup, MCP/HTTP,
and sandboxed SDK functionality live in this repository.
[Release checks and publishing](docs/internal/RELEASING.md) describe the installation
pipeline. Agent scheduling and a human web interface are outside the current scope.

<p align="center">
  Built for work that carries on.<br>
  <a href="LICENSE">Apache 2.0</a> · <a href="CONTRIBUTING.md">Contributions welcome</a>
</p>
