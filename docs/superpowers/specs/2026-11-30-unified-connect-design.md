# Unified Camp connection and device invitations

Status: design approved and implemented; verification and review recorded in the plan.

## Intent and selected approach

A new device must connect to an existing Camp and its selected local harnesses
with one command. Local setup must use the same connection implementation after
preparing its server. No project directory is needed. Archive imports are an
interim deployment workaround, not the product onboarding flow.

Approaches considered:

1. **Selected:** `setup` prepares a local server, then enters a common connection
   flow; `connect` enters that flow for an existing server or saved profile.
   This matches the commands' meaning and removes two identity/install paths.
2. Keep all identity onboarding under `setup --server` and make `connect` only
   an installer. Smaller change, but retains the confusing split encountered
   when connecting the owner's laptop; rejected by the user.

Continue in Go with existing dependencies and component boundaries. No new runtime
dependency or object-store key layout change is required by this design.

## User-facing commands

```sh
# Prepare a local instance, then connect selected harnesses.
camp setup --clients codex,hermes

# Connect a new device: prompt for an invitation if access is not saved.
camp connect codex hermes --server https://camp.example.com

# Use an existing saved connection; no invitation required.
camp connect gemini --profile work

# Create an invitation on the server host using its private admin credential.
camp invite create --public-url https://camp.example.com
camp invite revoke <id>

# Automation supplies the invitation on stdin, never in command arguments.
camp connect codex hermes --server https://camp.example.com --invite-stdin
```

`setup` only configures requested harnesses; it does not silently install all
known ones. Default integration is user-wide. Explicit `--project` changes only
harness installation scope, not server ownership or credential storage.

Interactive connect prompts for a code only when saved access is absent and the
server requires an invitation. With explicit invitation input, skip anonymous
registration. Without it, first attempt the new retry-safe connection endpoint:
an explicitly open server can provision immediately; a closed server returns
`invitation_required` without creating a user, agent or claim reservation. Only
then prompt. Noninteractive input on a closed server without `--invite-stdin`
fails with an actionable instruction rather than hanging. No separate public
admission-discovery endpoint is needed. An invalid/revoked saved credential
fails visibly; it must not silently register another identity. Explicit invitation
input authorizes replacing access, while keeping the old profile intact until a
new credential is verified. Invitation secrets never enter URLs, logs, previews,
error text or rendered harness configuration. The command prints a prompt, not
the input code. Terminal echo/masking is a CLI detail to resolve without adding
unapproved dependencies; noninteractive input is always supported.

For invitation creation, `--public-url` specifies only the address printed in the
connection instructions. It does not redirect where the administrator credential
is sent: creation uses the local configured loopback endpoint and private
`server-admin` credential. An explicit `--profile` instead uses that saved
endpoint and credential and must have admin permission. This avoids sending a
local admin token to an arbitrary public URL. The server ID is not inferred from
a display name. An invitation code can only be redeemed on the server storing it.

## Common connection flow

Extract reusable orchestration into `installer/connection` (name is a builder
choice). CLI commands remain thin adapters; `camp-cli` never imports engine code.

1. Parse/validate/deduplicate harness names and scope; reject incompatible
   OpenCode schemas before registration or configuration writes. Preflight all
   selected harness destinations before consuming an invitation. Offline preview
   preflights existing files but must never claim access was verified.
2. Resolve the server URL and named profile. Explicit URLs are normalized. An
   existing profile name cannot silently change servers. Select a saved profile
   for the endpoint only if the match is unique; ambiguity requires `--profile`.
   New remote profiles get a deterministic hostname-derived name; collisions
   with different normalized endpoints fail and request an explicit name.
   Local setup retains `local`; new remote setup must not overwrite it. Without
   an explicit URL, `connect` uses the selected saved profile (default `local`);
   if absent, request `--server` or `setup`, never invent a local connection.
3. Reuse and verify a saved credential through `/v1/identity`. Otherwise obtain
   access using a local setup's admin provisioning, an invitation, or the existing
   explicit open-registration policy. Local provisioning and open registration
   remain supported compatibility paths; invitations must work with registration
   disabled. A closed server must never be opened as part of connect.
4. Verify newly obtained access, then atomically replace the profile file and save
   its credential privately. Credential is persisted before its referencing
   profile; orphan private credentials are safe, dangling profiles are not.
5. Preflight again and install selected harnesses with the verified profile and
   permanent launcher path. Always idempotently reconcile selected integrations
   rather than skipping forever because a past setup recorded them as complete.
   Report per-client results and completed clients on a partial filesystem failure.
   An install retry reuses the saved identity and never consumes another invitation.

Setup owns config/runtime acquisition, instance bootstrap and service startup,
then delegates to this connection flow. `setup --server` remains a compatible
alias into remote connection; it starts no server and downloads no runner.
`register` remains the low-level registration command, reusing the same profile
persistence helpers. Its existing semantics need not be expanded to invitations.

A single client retains its established preview shape; several clients retain
`clients: [{client, preview}]`. `connect --print` stays entirely offline: it never
contacts the server, consumes an invitation, saves a profile, or starts a service.
It can render for a proposed endpoint/profile but labels access as unverified.
Reject `--print` combined with invitation input before reading stdin.
`generic` and Claude Desktop retain manual integration results without pretending
that configuration snippets establish live access.

`--server` is the canonical endpoint flag. Keep `--url` as a deprecated alias
with the same effective endpoint behavior, rejecting contradictory explicit flags.
Keep `--name` as the MCP configuration entry name for connect; add `--agent-name`
for the device's display name. Setup's existing `--name` remains an agent name.
Preserve existing named profiles, legacy setup state and credentials on upgrade.

## Invitation scope and authorization

Initial scope: an administrator invites another device of the instance owner
(`user-owner`) into the server-configured starter workspace. No organization/user
invites, role selection, arbitrary space selection, browser login, or SSO in this
iteration. These are explicit scope limits, not implicit future permissions.

- Admin-only creation/revocation API. CLI never copies an admin credential to
  the invited device. Default expiry 15 minutes; configurable up to 24 hours.
- Code contains an opaque invitation ID and at least 256 random secret bits.
  Store only its hash. Reveal the code only in the creation response; listing
  or diagnostics never recover it. A long random code avoids a new short-code
  brute-force surface. Bound HTTP inputs and attempts without leaking validity.
- Pin owner, workspace, role/scopes, expiry and issuing principal hash when
  created. Scope is exactly the configured starter workspace with writer access
  and read/write/propose, matching current owner provisioning. Issuer must be a
  current administrator and retain authority through finalization.
- Invitations do not grant arbitrary roles or create a user selected by the
  redemption request. Request fields are strictly decoded.
- Completed device tokens are agent-bound, scoped, expire no later than one year
  or the issuer credential, and use `ParentHash` to preserve existing revocation
  validation. Revoking an unclaimed/pending invitation denies redemption.
  Revoking a consumed invitation blocks further exchange/replay but does not
  itself revoke the already-issued agent; existing agent/token revocation does.
- Distinct device claim attempts against the same invitation cannot both succeed.
  Missing, expired, revoked, used-by-another-claim, or mismatched codes fail closed.

## Retry-safe connection claims and publication

A lost response must not strand a valid invitation or create a second identity.
This guarantee covers every NEW connection: invitation redemption, local admin
provisioning, and open registration. Before its first exchange the client generates
a random claim ID and a random 256-bit proposed device credential. Save both,
device labels, endpoint, and invitation secret when present, in a private 0600
pending record before network I/O. Never overwrite a reserved/potentially accepted
pending attempt with a different code or labels. Resolve it or explicitly cancel
it first. A definitive `invitation_required` response made no server reservation,
so the client may add a code while retaining the claim ID and credential. Pending
state is outside workspace backups and is removed only after profile persistence.

POST `/v1/connections` carries a claim ID, proposed credential, device labels
and optional invitation code in its body. Admission modes are local admin bearer,
invitation, or explicit open-registration policy. Bearer and invitation inputs
are mutually exclusive; invalid presented authorization never downgrades to open
registration. Closed anonymous requests return `invitation_required` with no
identity or reservation writes. Open mode creates one new user and agent bound
to the durable claim; local/admin and invitation modes bind to the instance owner.
An open-policy change to disabled fences unfinished anonymous claims. Require HTTPS for non-loopback endpoints
when transmitting invitations or credentials; existing loopback HTTP remains valid.
Do not follow redirects on authenticated or redemption requests. The server stores
only credential hashes, never the plaintext proposed token or invitation secret.
It returns identity metadata, not a newly generated unrecoverable credential.

Persist a connection claim and allocate one fixed pending agent (and an open
mode user) in one control DB transaction, recording the admission mode, established
owner, issuer/invitation binding, and claim fingerprint (claim ID, credential hash,
device labels). Invitation mode also reserves its invitation in that transaction.
Exact same claim retries resume; changed fields fail. This path must not use
display-name matching as an idempotency key. Insert principals only if their hash
is absent; a proposed credential must never overwrite an existing principal or
attach another agent to it, even on a malicious hash-collision attempt. Grant workspace access through
the existing CAS Commit path, using a stable claim operation/fingerprint so even
concurrent or pending retries cannot restore an independently removed grant. Only after that succeeds, finalize the principal,
agent activation, completed claim receipt and consumed invitation (when present)
in one control transaction. Finalization rechecks the applicable admission policy,
invitation state/expiry, current issuer authority and owner status; pending/revoked/expired claims never activate a credential. Concurrent
resumers may retry the same CAS grant but cannot activate distinct agents/tokens.

A stopped/restarted server resumes the persisted claim. An interrupted grant can
leave a pending agent and an inert ACL entry but no usable credential. A completed
claim retry returns the same metadata and does not regrant access or reactivate a
revoked token/agent. Exact completed retries may work after the original invitation
expiry (it expired for NEW claims), while invitation revocation and current
credential/owner/issuer validation still deny them. Client verifies the proposed
credential using `/v1/identity` before final profile persistence.

Create client pending state before consuming access; protect it with the same
cross-process locking discipline as profile setup. Network timeout, process exit
and filesystem failure have explicit resume messages. A fresh attempt after local
pending state was lost requires a new invitation for invitation mode. A reserved claim without its local credential
is never recoverable by display name; do not weaken single-use rules.

## Server components and persistence

`camp-server/camp`: invitation policy/service and a common durable connection-claim service for all three admission modes, and
shared registration helpers for workspace grants and principal construction. Keep legacy registration semantics
stable; do not opportunistically redesign all identity management.

`camp-server/control`: additive invitation/claim migration, transactional claim reserve
and finalize operations, and receipt persistence for SQLite and PostgreSQL.
Identity rows, invitations and claims remain control state. No document metadata
or object-store format changes. Grant publication stays exclusively in Commit.

HTTP: authenticated admin `POST /v1/admin/invitations` and
`DELETE /v1/admin/invitations/{id}`, plus `POST /v1/connections` with explicit admission resolution outside
the bearer-required group. The legacy `/v1/agents/register` stays compatible:
its requests without a claim keep their old response semantics; new setup/connect
never use this response-loss-unsafe path. The new claim endpoint returns metadata
only, as above. Invalid presented authorization never downgrades to open registration. Error bodies carry categories without reflecting request secrets.

Extend SQLite-to-PostgreSQL control import to preserve invitations and claims;
old source schemas without the additive tables import as empty, and partially
reserved claims retain their exact identity/fingerprint. Do not lose outstanding
invites when migrating an installation. Consumed receipts migrate too.

No new SDK method, Monty callback or MCP tool is needed. This feature belongs to
installation and the control plane. No deployed host upgrade, key rotation,
release or public registration change is implicit in implementation approval.

## Acceptance and validation

- Local setup followed by connect/reconnect uses the same shared orchestration.
- A fresh isolated device can use one connect command with an invitation against
  a closed server and install Codex/Hermes using one verified named profile.
- Remote connect never starts a service, downloads runtime packs, rewrites local
  server config or clobbers a different server's profile.
- Corrupt/unknown clients fail before access exchange; preview is offline and
  contains neither invitation nor credential nor foreign client settings.
- Repeats after lost response, process exit and disk-write failure reuse the same
  agent/credential; races across distinct claims allow at most one winner.
- Expiry, revocation, disabled owner, altered claim, wrong endpoint, redirects,
  malformed request and failed grant leave no usable unauthorized credential.
- Revoke during a pending claim fences finalization. Completed retries never
  recreate removed ACL grants or revive revoked credentials.
- SQLite and PostgreSQL run the same invitation contract, with concurrent reserve
  and finalize tests and old/new schema import tests.
- Existing setup/register/connect compatibility, project instruction preservation,
  all harness adapters and dependency direction remain covered.
- Run build, full tests, full race suite, vet, npm launcher tests and required
  native/container candidate checks for the implementation. No SDK changes imply
  no new sandbox exposure; live HTTP + bridge write/read validates onboarding.

## Builder choices

Exact helper names, package split within installer boundaries, SQL column layout,
claim-lock representation, and test fixture layout are implementation choices.
The command semantics, replay guarantees, admission policy, secret handling and
server publication boundary above are part of the proposed contract.

## Builder-check resolutions

A fresh builder identified two material ambiguities, resolved as design choices:

- Retry safety covers all new setup/connect admission modes through the shared
  claim endpoint. Legacy raw registration remains compatible but does not acquire
  a new response-loss guarantee implicitly.
- A fresh connection without an explicit code attempts claim-based open admission
  first. Closed admission returns a typed, mutation-free `invitation_required`
  response, after which interactive clients prompt and automation requests stdin.
