---
slug: /development
---

# Configuration and administration

## Persistent configuration

Camp resolves settings from a JSON configuration file: `$CAMP_CONFIG`, then
`./camp.json` if present, then the OS user configuration directory
(`~/.config/camp/camp.json` on Linux). When no file exists, the historical
defaults rooted at the working directory apply, so existing `CAMP_*`
workflows are unchanged.

Precedence for each setting: defaults → configuration file → `CAMP_*`
environment variables → CLI overrides. Paths inside the file resolve against
the file's directory, not the caller's working directory. `camp config`
prints the resolved configuration without secrets.

Camp validates configuration updates before replacing the file. Configure the
[AWS SDK credential source](S3.md#credentials-and-sdk-options) on the server.
Changing storage backends for an existing workspace requires a data migration.

## Agent registration

The selected control database also stores Camp-local users and their agents. A credential
may carry `agent_id`; authentication then requires that agent and its owner
to be active. Legacy principals (including `brain-curator` grants) are
unaffected.

`POST /v1/agents/register` registers an agent from a display name (and an
optional client label only — the request cannot choose an owner, role,
space, or scopes). With a valid agent credential it registers under that
credential's user; without one it works only when
`registration.mode = "open"` and then creates a new Camp-local user. A
presented-but-invalid credential fails closed. `GET /v1/identity` verifies
a saved credential and reports its user and agent. The server — through
`registration.starter_workspace` — selects the granted workspace (writer
access) via the normal CAS commit path; the agent row stays `pending` and
no credential is issued until that grant commits.

## Sharing a team space

Creating a space with `kind: "team"` does not grant every agent access. Its owner
can write; other agents need a matching space or section grant, as well as a
token listing the space and required scopes.

As an administrator, call `GET /v1/admin/spaces/workspace` to read existing
space-level grants. Open a session with `POST /v1/sessions/start` and body
`{"primary_space":"workspace"}`. Use the returned `snapshot` as the expected
commit when updating access:

```http
PUT /v1/admin/spaces/workspace/access
Authorization: Bearer <admin-token>
Content-Type: application/json

{
  "expected_commit": "<snapshot-from-start>",
  "access": {
    "share": [{"subject": "agent-two", "role": "writer"}]
  }
}
```

The access update replaces the space-level grants. Include any existing grants
you intend to keep. A stale `expected_commit` produces a conflict; fetch the
current state before retrying. Issue `agent-two` its own token with `workspace`
in its space list. See the [document model](MODEL.md) for section overrides.

## Device connections and invitations

Local setup prepares the server and runtime. Use `connect --server` or
`setup --server` to connect directly to an existing server. Repeating the
installation updates the selected clients' instructions.

`connect --profile NAME` verifies saved access before editing harnesses. With no
endpoint, the default profile is `local`; a missing profile asks for setup or a
server URL. Remote names derive from the server host/port; ambiguous matches or
name collisions require an explicit `--profile`. A saved profile cannot silently
switch endpoints. `--url` remains a deprecated alias for `--server`; conflicting
explicit values are rejected. `connect --name` is the MCP server entry name;
`--agent-name` names the device. Setup retains its existing agent `--name`.

For public admission, set `registration.mode` to `open` and
`registration.starter_workspace` to the intended existing workspace in the server
configuration, then restart the server. A new server can use
`camp-server setup --open-registration`. A fresh client runs
`camp connect codex hermes --server https://camp.example.com` without an invitation,
stdin input or a pre-existing profile. It creates a separate user and device with
writer access to the starter workspace, not a device of `user-owner` or an
administrator. The same durable connection claims handle interrupted retries.
Returning the mode to `disabled` stops new public admission and unfinished open
claims; already-issued credentials remain valid. Public admission does not make
the document API anonymous: reads and writes still require the issued credential.

Create an invitation to a closed server on the host with
`camp invite create --public-url https://camp.example.com`
(default TTL 15m, maximum 24h). By default this uses the local configured port on
loopback and the administrator credential stored privately for that configuration. `--public-url` only
changes the printed address and never redirects administrator authentication.
An explicit `--profile` uses that profile's endpoint/credential; the API enforces
administrator access. Only devices of `user-owner`, with writer access to the
server-configured starter workspace, are supported in this iteration.

New connections POST a durable random claim ID and proposed random device
credential to `/v1/connections`. Admission uses admin provisioning, a one-time
invitation, or explicitly enabled open registration. Closed anonymous requests
return `invitation_required` without allocating an identity. Interactive clients
then prompt; automation must pass `--invite-stdin`. Secrets stay out of command
arguments and URLs. HTTP secrets are allowed only on loopback; redirects are not
followed. The legacy `/v1/agents/register` is unchanged and does not acquire the
new claim replay guarantee.

Before exchange, connection state is written privately under the client profile
directory. The pending state includes the proposed device credential and admission
proof (the invitation or, for local provisioning, the existing admin credential).
Only hashes enter server control storage. Do not publish pending files or include
them in workspace-only backups. The client writes the final credential before
publishing its verified profile, then removes pending state. Repeating after a
lost response or disk failure uses the same claim/agent. `--reset-pending`
explicitly abandons an unresolved local attempt; it does not revoke an agent that
the server might already have activated. Obtain a new invitation if its one use
was reserved by the abandoned attempt. Invalid saved credentials never silently
create another identity; supply an invitation explicitly to replace access.

Pending invitation expiry/revocation blocks activation; consumed invitation
revocation blocks exchange but does not revoke the already-issued agent token.
Use token/agent revocation for that. SQLite-to-PostgreSQL control import preserves
outstanding invitations and connection claims; older SQLite schemas import these
new tables as empty. Stop and settle active runs before migration as before.

`connect --print` is offline and labels access `unverified`; it validates the
client files but performs no identity verification or profile writes. It rejects
invitation/pending-state flags before reading stdin. A single client retains the
usual preview object; multiple clients return `clients` with per-client previews.
Manual clients still require manual configuration after their snippets are printed.

## Camp startup instructions

After setting up a Camp profile, run `camp connect <client>` (`claude-code`,
`codex`, `cursor`, `hermes`, `gemini`, `opencode`, `opencode-v2`, `zcode`, `windsurf`, or `cline`). The default installation is user-wide and does not depend
on the current directory or a Git repository. `camp setup` uses the same default.
Use `--print` for a JSON preview of destination paths and Camp-owned additions;
preview does not write files, contact Camp, or print unrelated private settings.
Reload the client to load the integration.

`camp connect codex claude-code gemini --profile remote` installs several
harnesses against the same existing profile. Comma-separated names also work;
duplicates are installed once. Unknown names and conflicting OpenCode schemas
are rejected before writes, then all selected configurations are preflighted.
Filesystem/concurrent-edit failures during application report which clients
already completed. `--print` produces one JSON object with a `clients` array;
each item has `client` and `preview` (the usual single-client preview object).
Each preview is evaluated independently against the current files; application
rechecks each client before writing. In project scope, if `AGENTS.md` is absent
but `CLAUDE.md` or `CONTEXT.md` exists, Codex uses `AGENTS.override.md`. This keeps
OpenCode's existing fallback instructions visible regardless of install order,
including separate connect calls.
A single-client call retains its original output format. `--project`, `--name`
and `--profile` apply to all selected clients.

| Client | Default connection | Default startup delivery |
|---|---|---|
| Claude Code | `~/.claude.json` | `~/.claude/settings.json` SessionStart hook and `~/.claude/skills/using-agent-camp` |
| Codex | `~/.codex/config.toml` | Effective nonempty `~/.codex/AGENTS.override.md` or `AGENTS.md`, plus `~/.agents/skills/using-agent-camp` |
| Cursor | `~/.cursor/mcp.json` | `~/.cursor/hooks.json` sessionStart hook, owned script under `~/.cursor/hooks/`, and `~/.cursor/skills/using-agent-camp` |

Additional native adapters:

| Client | Default connection | Startup and skill |
|---|---|---|
| Hermes | `$HERMES_HOME/config.yaml` (default `~/.hermes`) | Managed block in existing `SOUL.md`; `skills/using-agent-camp` |
| Gemini CLI | `~/.gemini/settings.json` | Effective `~/.gemini/GEMINI.md`; `.gemini/skills/using-agent-camp` |
| OpenCode 1/2 | `~/.config/opencode/opencode.jsonc` or existing supported config | `AGENTS.md` in config directory, or existing effective fallback instructions; `skills/using-agent-camp` |

Hermes requires an initialized profile with nonempty `SOUL.md`. Its MCP config is
profile-wide, so `--project` fails before writes. Explicit absolute `HERMES_HOME`
selects the intended profile; Camp does not switch Hermes profiles.

Gemini honors absolute `GEMINI_CLI_HOME` as the home containing `.gemini`.
A single custom `context.fileName` is honored; filename arrays, interpolated
filenames, and system context/skills/admin policies require manual configuration.
Launcher paths containing dollar signs are rejected because Gemini interpolates
settings values. Gemini may suppress even user MCP servers in untrusted folders;
normal client trust rules apply. Camp does not grant trust or tool permissions.

OpenCode honors absolute `XDG_CONFIG_HOME` and `OPENCODE_CONFIG_DIR`. Use
`opencode` for the V1 `mcp.NAME` schema and `opencode-v2` for V2
`mcp.servers.NAME`. Existing JSONC comments are retained. Multiple effective
configuration files, `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` overrides,
wrong schema, and disabled instruction discovery require manual configuration.
When `AGENTS.md` is absent, an existing effective `CLAUDE.md`/`CONTEXT.md`
fallback receives the managed block so installing Camp does not hide its rules.

Windsurf stable editor v1.9577.24 with Cascade on Linux x86-64 is an
experimental user-only target. Select `windsurf` explicitly. Resolve all
three [Windsurf files](CLIENTS.md#windsurf-editor) from the home directory
so the symlink check includes `.codeium`. Check the 6,000 Unicode code point
limit after merging the bootstrap. On reconnect, prove ownership of the
old command and validate the separate skill. Preserve the exact bytes of
`disabledTools` and unrelated settings by patching only changed fields.
Run `go test -count=1 -run 'Windsurf|OwnershipMatrix' ./camp-cli/...`.
Check both orders of a mixed connect for zero writes and zero requests on
refusal. Verify refresh, a new Cascade conversation and restart separately.

ZCode Desktop 4.2.1 is experimental. Select `zcode` explicitly. The adapter
supports only user settings for the built-in agent and local projects with
the default data directory. It patches strict JSON at `mcp.servers` in
`~/.zcode/cli/config.json`, manages a block in `~/.zcode/AGENTS.md` and installs
`~/.zcode/skills/using-agent-camp/SKILL.md`. It preserves a disabled owned
server and checks skill ownership independently. A first native user server
must not hide shared servers in `~/.agents/mcp.json`. Check the current
directory for same-name project overrides, without changing project files.
See [ZCode setup and recovery](CLIENTS.md#zcode-zai).

With a temporary home and private profile store, run
`go test -count=1 -run 'ZCode|OwnershipMatrix|Disabled|EnableHint' ./camp-cli/...`.
Check refusal before registration and before writes in both mixed-client
orders. Keep detection, a successful tool call, and a correctly completed
fresh task separate in the evaluation.

[Cline for VS Code](CLIENTS.md#cline-for-vs-code) targets 4.1.25 on macOS
and Linux. Keep this experimental adapter user-only. The wizard accepts
explicit selection and saved choices. Validate Cline paths before network
access. Preserve disabled servers and skills independently. See the
[configuration and live checks](https://github.com/denisqq/agent-camp/blob/main/docs/evaluations/camp-bootstrap.md#cline-vs-code-extension-4125-2026-12-30).

To remove these integrations, remove the named MCP entry, the
`using-agent-camp` skill directory, and only the managed instruction block
between the Camp markers. Keep the surrounding identity/instructions and all
foreign settings. Exact paths appear in the install output and `--print`.

Absolute `CLAUDE_CONFIG_DIR` and `CODEX_HOME` values select custom client profiles.
For Claude, the MCP file, settings, and skill use the custom directory. For
Codex, configuration and global instructions use `CODEX_HOME`; user skills stay
under `~/.agents/skills`, the client's documented user discovery location.

The bootstrap requires initial orientation and bounded reading, and preserves
significant results only when authorized. The agent chooses a space from the
task, user context and discovery. No project or space ID is required in advance.
An optional project association is extra context. Follow-up replies reuse the
current task; unavailable service is reported, and independent work can continue.

`camp connect <client> --project` remains available for a directory-specific
installation. It adds local configuration plus a Claude hook, Codex instruction
block, or Cursor always-applied rule. Project trust and normal instruction
precedence apply. It does not remove or overwrite existing user integration.

When updating an instruction block, Camp expects each marker on its own
line, without indentation or trailing spaces. If a marker appears within
a line, even in an example, installation stops before writing files.
Save the current file and any existing `.camp-backup` separately before
editing. Compare them for missing instructions, then remove literal markers
from examples or correct the boundaries of the intended block. A later update
can replace the backup.

Camp checks both markers in the original text for Markdown code fences
made of backticks or tildes. It also checks where a new block would start.
If an example contains a marker, replace the literal marker in the example
with a description. Close any unfinished example before the Camp block.
If an earlier install already replaced your example, recover its text from
the saved backup or file history and keep any later edits.

For Cursor project rules, keep the markers below the closing `---` of the
YAML header. Move a personal rule to a separate file before installing Camp
if it occupies `.cursor/rules/agent-camp.mdc`.

The check targets top-level Markdown fences. It can misinterpret HTML or
complex nested lists and quotes. Markdown readers can disagree about
whether an empty list item or a list starting at a number other than 1
follows an indented code block. Camp checks both readings and stops if
either places a marker or the insertion point inside a fenced example.
For a standalone example, leave a blank line before it and use unindented
opening and closing fences. Remove literal Camp markers from examples
before connecting.

To remove startup delivery, remove only the managed block between
`<!-- camp:bootstrap:start -->` and `<!-- camp:bootstrap:end -->` in the effective
Codex instruction file, the Claude SessionStart handler whose `statusMessage` is
`Camp workflow` (or the earlier `Camp project workflow`), or the Cursor
`sessionStart` entry invoking the owned `agent-camp-bootstrap` script. Remove
that owned script too if no longer referenced. For a project Cursor install,
remove its owned `.cursor/rules/agent-camp.mdc`. Preserve unrelated instructions
and hooks. Installation output lists the exact paths for the selected scope.

To remove the connection too, remove only its named MCP entry/table and the
`using-agent-camp` skill directory. Existing files are backed up as `.camp-backup`
before replacement; backups may contain private settings and should not be
committed. Remove them when no longer needed. Existing directory-specific Camp
entries from earlier installs remain in place and can override user entries;
review them explicitly if switching profiles.

See the [validation and support matrix](https://github.com/denisqq/agent-camp/blob/main/docs/evaluations/camp-bootstrap.md). User-level
Cursor hooks apply to local clients; cloud agents do not load your local home
directory, so use project or managed configuration there.

## Database selection

SQLite is the default. PostgreSQL 16+ is supported for control state and search;
use a separate existing database per installation. The configured role needs
permission to create the `camp_control` and `camp_index` schemas, tables and
indexes. Camp runs versioned, transactional initialization; it does not create
the database. Each schema defaults to eight connections. See
[connection pool settings](POSTGRESQL.md#tune-the-connection-pools) for limits
and timeout defaults.

Select during initial installation:

```bash
camp setup --database sqlite
# Supply CAMP_DATABASE_URL through your environment or secret manager:
camp setup --database postgres
# Alternatively paste/provide the URL on stdin and end input:
camp setup --database postgres --database-url-stdin
```

Server-only installations accept the same `--database` and
`--database-url-stdin` flags on `camp-server setup`. To configure the database
separately, use `camp setup database --driver postgres --database-url-stdin`.
Setup stores the entire URL privately, saving only its credential reference in
configuration. Protect that private credential directory alongside other Camp
credentials. Use `sslmode=verify-full` and an appropriate trust root for remote
PostgreSQL connections. Database URLs must percent-encode reserved characters
in usernames/passwords.

```json
{"database":{"driver":"postgres","credentials_ref":"database-<generated-id>"}}
```

`CAMP_DATABASE_DRIVER` overrides the saved backend, and `CAMP_DATABASE_URL`
overrides its private connection reference. Neither variable changes document
storage. `camp config` never emits the URL. PostgreSQL mode opens no SQLite
control/index files and does not fall back to SQLite on a connection failure.
When relying exclusively on environment settings, supply them on every start.
With PostgreSQL selected you can provide `PGHOST`, `PGDATABASE`, and `PGUSER`
along with password and TLS settings, without a URL.
For container setup and startup, see [PostgreSQL control database](POSTGRESQL.md).

### Move an existing SQLite installation

Backend selection alone does **not** migrate existing identities or receipts.
Setup refuses to switch an existing control database until you acknowledge a
completed offline migration with `camp setup database --migrated`.
The supported import is offline, one-way SQLite to an empty PostgreSQL control
schema:

1. Finish outstanding runs and stop the source and destination Camp servers.
   Back up the SQLite control database with a SQLite-aware backup or a consistent
   stopped copy including any WAL data. Back up workspace objects separately.
   Before changing the driver, run `camp config` in both the service and
   update environments. Stop on `sqlite_path_conflict`. For example, with
   `/srv/camp/camp.json` and `CAMP_ROOT=/data`, setting the exact absolute
   default under `/srv/camp/camp-data` could previously select a database
   under `/data`. [Resolve both paths](SQLITE.md#resolve-a-path-conflict)
   and verify them again. Keep the environment and symlink targets stable
   for retries. The import uses the separate `--from-sqlite` argument, resolved
   from the working directory. Supply the verified control database explicitly.
   The `--migrated` acknowledgement cannot bypass a path conflict.
2. Set `CAMP_DATABASE_DRIVER=postgres` and `CAMP_DATABASE_URL` to the destination
   for the migration process; leave the persistent configuration unchanged.
3. Run `camp-server migrate-control --offline --from-sqlite /path/control.sqlite`.
   The import preserves users, agents, token hashes, session versions, receipts,
   invitations, and claims.
   It refuses a nonempty destination and active/pending runs. Failure rolls back
   all imported rows; the source and active configuration are never changed.
4. Persist the new choice with `camp setup database --migrated --driver postgres` (while the
   destination URL remains in the environment), then run `camp-server index` to
   rebuild search from the existing document store.
5. Start Camp and check connectivity with `camp doctor`. Verify `map()` in a
   fresh client session. The existing admin and agent
   credentials remain valid; do not bootstrap a fresh identity database instead
   of importing an existing one.

A workspace backup excludes the control database. Back up PostgreSQL control
state separately. The search schema is rebuildable. Switching back to the old
SQLite file after writes to PostgreSQL loses those newer operational updates;
there is no automatic reverse migration.
