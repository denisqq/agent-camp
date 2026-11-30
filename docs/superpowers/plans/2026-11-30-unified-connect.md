# Unified Connect Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Connect a new device and multiple harnesses with one command, sharing local setup's onboarding flow.

**Architecture:** A durable server connection claim binds an admission decision to one pending agent and proposed credential. SQL reserve/finalize operations surround the existing CAS workspace grant. Installer connection orchestration persists pending client attempts and verified profiles; CLI setup/connect share the same batch harness installer.

**Tech Stack:** Go stdlib, existing goqu/SQLite/pgx, cobra, existing YAML/JSONC adapters. No new dependencies.

**Spec:** docs/superpowers/specs/2026-11-30-unified-connect-design.md

## Global Constraints

- Default user-wide integration; no project prerequisite. Preserve explicit `--project` behavior.
- Invitation expiry defaults to 15 minutes; maximum 24 hours; 256 random secret bits.
- New connection retries reuse one identity and proposed credential in all admission modes.
- Control state stays in SQL; workspace ACL publication stays exclusively in Commit.
- Remote secrets require HTTPS except loopback; authenticated requests never follow redirects.
- CLI imports installer/shared internal packages, never engine packages.
- Offline `--print` never consumes an invitation or saves a profile; reject invitation input before reading stdin.
- Preserve legacy profiles/registration and `setup --server`; do not upgrade the deployed host or publish a release implicitly.

## Review Focus

- A lost response followed by a different claim must not steal a reserved invitation.
- Revoke/expiry/issuer revocation during a grant must fence credential activation.
- Chosen credential hashes must never overwrite another principal.
- Ambiguous endpoint/profile matches and explicit profile collisions must not rewrite other connections.
- Shared instruction destinations and transient install failures must not cause identity duplication.

---

### Task 1: Durable control-plane claims

**Files:** create `camp-server/camp/connections.go`, `camp-server/control/connections.go`, `camp-server/control/connections_test.go`; modify control.go/migrate.go and migration tests.

**Interfaces:** camp types `Invitation`, `ConnectionClaim`, `ConnectionRequest`, `ConnectionResult`, `ConnectionStore`. Store methods: `CreateInvitation(ctx, Invitation) error`, `Invitation(ctx, string) (Invitation,error)`, `RevokeInvitation(ctx,string) error`, `Claim(ctx,string) (ConnectionClaim,error)`, `ReserveClaim(ctx,ConnectionClaim) (ConnectionClaim,error)`, `FinalizeClaim(ctx,ConnectionClaim,Principal,func() error) error`. Claims carry fixed user/agent records, fingerprint, admission binding, expiry and completed state; no plaintext secrets.

- [x] Add `TestConnectionStoreContract`: reserve exact replay returns same agent, changed fingerprint conflicts, two distinct claims share at most one invite, completed finalization is stable, principal collision fails, revoked/expired invitations cannot finalize. Run against SQLite and PostgreSQL.
- [x] Run `go test ./camp-server/control -run Connection -count=1`; expected compile/test failure before implementation.
- [x] Implement additive schema, transactional reserve/finalize, claim/invitation serialization and backend-neutral SQL. Use conditional updates for cross-process fencing; agent activation, principal insertion and completed receipt commit atomically.
- [x] Extend stopped SQLite import for new invitation/claim tables and old schemas; add `TestImportSQLitePreservesConnectionClaims`.
- [x] Run targeted tests green and commit `feat: persist invitation and device connection claims`.

### Task 2: Admission service and HTTP

**Files:** create `camp-server/camp/connections_test.go`, `camp-server/api/connections.go`, `camp-server/api/connections_test.go`; modify registration.go, api/http.go, runtime/server.go.

**Interfaces:** `ConnectionService{Registrations *RegistrationService, Claims ConnectionStore}`; `CreateInvitation(ctx, Principal, time.Duration) (Invitation,string,error)`; `RevokeInvitation(ctx,Principal,string) error`; `Connect(ctx,*Principal,ConnectionRequest) (ConnectionResult,error)`. Request fields: claim_id, credential, name, client, invitation. Result: user_id, agent_id, workspace; no token. API routes POST /v1/connections, POST /v1/admin/invitations, DELETE /v1/admin/invitations/{id}.

- [x] Add `TestConnectionAdmission`: closed/no-code is mutation-free invitation_required; admin and open admission replay same identity; invite consumes once; disable owner/revoke issuer/revoke invite fails; interrupted grant resumes; completed retry never regrants ACL or revives revoked token. Add HTTP strict-field/invalid bearer/secret-redaction tests.
- [x] Run `go test ./camp-server/camp ./camp-server/api -run 'Connection|Invitation' -count=1`; expected failing tests.
- [x] Implement bounded inputs, fixed owner/scopes, hashed codes/credentials, durable claims and admission validation; reuse the existing CAS grant helper with pinned workspace. Finalize revalidates SQL issuer/owner/invitation status; return safe categorized errors.
- [x] Wire into production HTTP runtime and regression fixtures; keep legacy registration path unchanged.
- [x] Run targeted tests green and commit `feat: redeem retry-safe device invitations over HTTP`.

### Task 3: Shared installer connection orchestration

**Files:** create `installer/connection/connection.go`, `http.go`, `state.go`, `connection_test.go`; modify installer/setup/setup.go and tests as compatibility adapter.

**Interfaces:** `connection.Options{Server,Profile,AgentName,Launcher,AdmissionToken,Invitation,Local,ConfigDir}`; `connection.Connect(ctx,Options) (profiles.Profile,error)` and a typed `ErrInvitationRequired`; HTTP/FS seams for fault tests. `setup.Run` delegates identity/profile work and preserves Result/client installer compatibility.

- [x] Add tests for profile reuse, separate endpoint profiles, explicit name collision, ambiguous endpoint matches, corrupted credentials, open/closed admission and pending-attempt recovery after accepted-but-lost response/profile persistence failure.
- [x] Add tests rejecting non-loopback HTTP secrets and redirects without leaking invitation/credential in errors.
- [x] Run `go test ./installer/connection ./installer/setup -count=1`; expected failing tests.
- [x] Implement private atomic pending state and credential-before-profile persistence with cross-process lock; retry existing claim before new identity. Verify access before profile publication. Read legacy setup state/profile connections without deleting old files.
- [x] Keep raw register legacy semantics; share safe credential/profile persistence helpers where applicable.
- [x] Run targeted tests green and commit `feat: share verified connection profiles across setup and connect`.

### Task 4: CLI commands and unified harness batch

**Files:** modify camp-cli/connect.go, setup.go, root.go; create connect_install.go, invites.go; extend connect_test.go/setup_test.go and new invites_test.go.

**Interfaces:** shared `installConnections(out,keys,profile,scope,name,printOnly)` for setup/connect; client preflight reused without writes. CLI --server canonical, --url deprecated alias; --agent-name separate from MCP --name; --invite-stdin reads bounded code; interactive prompt only after invitation_required.

- [x] Add failing command tests: one remote connect saves verified profile and installs two harnesses, same-profile reconnect requires no code, setup uses same batch validation, malformed last client fails before registration, conflicting flags fail, preview never reads invitation stdin or contacts server, absent saved profile requires server/setup, remote mode never launches local runtime.
- [x] Add invitation create/revoke tests: use only loopback admin or explicit privileged profile; public-url affects printed instructions only; no credential in output.
- [x] Run targeted CLI tests and observe failure.
- [x] Implement CLI adapters, route local setup through shared orchestration, preserve manual integrations and preview output shapes, reconcile selected clients on rerun instead of trusting DoneClients forever.
- [x] Run CLI suite/race green and commit `feat: connect devices and harnesses with one command`.

### Task 5: Documentation and complete verification

**Files:** README.md, docs/DEVELOPMENT.md, docs/MODEL.md, docs/ARCHITECTURE.md, docs/evaluations/camp-bootstrap.md; spec/plan status.

- [x] Document exact CLI examples, invitation policy, explicit local vs remote behavior, old server compatibility, resume/revocation semantics, preview limits and profile selection. Remove archive import from the recommended product path.
- [x] Run build, full tests with real Monty and disposable PostgreSQL, full race, vet, npm launcher tests, dependency boundaries and diff check. Expected all pass.
- [x] Run a disposable two-device live smoke through the built HTTP server + stdio bridge: closed server, invite, connect two harnesses in isolated home, map/start/run write/read, reconnect same identity. Do not mutate the running production deployment.
- [x] Request fresh whole-branch review, resolve important findings with failing regression tests, rerun affected checks and commit final verification.

## Execution ledger

- User approved the detailed design by saying "сделай" after its review and handoff.
- Continue inline on existing feature branch `codex/unified-connect`, following the in-place checkout approach used for the previous feature. No new worktree, host upgrade or release is required.
- Design builder review resolved retry-safety scope (all new connections) and open/closed admission precedence.

- Task 1: complete. Control contract tests failed before implementation; SQLite and PostgreSQL control suites passed with race detector. Disposable PostgreSQL listens on 127.0.0.1:32770.
- Task 2: complete. Admission service and HTTP contracts passed on SQLite/PostgreSQL with race detector, including legacy registration. Added interrupted-grant recovery and completed replay without ACL restoration.

- Task 3: complete. Shared installer profiles, durable pending claims, legacy profile reuse and accepted-but-lost-response recovery pass installer/setup/CLI race tests.
- Task 4: complete. Setup/connect use the same batch installer; invitation create/revoke and fresh-device connect tests failed on the old command implementation and pass on the new implementation.
- Ruling: FinalizeClaim takes an in-memory admission-check callback, evaluated inside the control transaction before activation. This makes the final policy fence explicit without moving configuration into workspace storage; wrong callback wiring could weaken admission, covered by TestConnectionPolicyClosesDuringGrant.
- Final: fixed issuer workspace/scope narrowing — TestConnectionFinalizeRejectsPrincipalCollisionAndRevocation RED→GREEN.
- Final: fixed policy disable between grant and activation — TestConnectionPolicyClosesDuringGrant RED→GREEN.
- Final: fixed legacy registration adopting a connection claim's pending agent — TestLegacyRegistrationCannotAdoptConnectionClaim RED→GREEN, with additive Agent.ConnectionClaimID.
- Final: fixed safe legacy profile names blocking connection — TestConnectionPreservesSafeLegacyProfileNames RED→GREEN.
- Final: regraded invalid agent labels from Minor to Important because setup --server could become stuck without a reset flag; fixed before pending persistence — TestConnectionInvalidLabelsDoNotPoisonPendingState RED→GREEN.
- Final: minor (deferred): simultaneously specifying equivalent --server/--url strings with different trailing slashes is rejected by the raw CLI alias conflict check. Either single flag works; deprecated --url alone remains supported.
- Added coverage for concurrent same-claim requests and migration of both pending/completed claims and pre-invitation SQL schemas.

- Task 5: complete. Build, full tests and full race passed with PostgreSQL and real Monty; vet, 11 npm launcher tests, dependency boundaries and diff check passed. Disposable new-device live smoke, Linux native/npm candidate smoke and container replacement smoke passed.
- The final setup URL-normalization helper now delegates to installer/connection; build/vet and installer/CLI race tests were rerun after removing the duplicate implementation.
- Final implementation and review fixes are committed together to keep the installer/CLI transition buildable. No new release, production host migration, or production harness changes occurred in this feature task.
