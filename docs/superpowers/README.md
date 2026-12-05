# Superpowers design and implementation artifacts

Specifications and implementation plans follow the Superpowers workflow.
Specifications live in `specs/` as `YYYY-MM-DD-<topic>-design.md`; plans live in
`plans/` as `YYYY-MM-DD-<topic>.md`.

| Work | Specification | Implementation plan | Status |
|---|---|---|---|
| Camp setup and agent onboarding | [Design](specs/2026-11-05-agent-camp-onboarding-design.md) | [Plan](plans/2026-11-05-agent-camp-onboarding.md) | Product scope agreed; implementation pending. |
| README product presentation | [Design](specs/2026-11-06-readme-presentation-design.md) | [Plan](plans/2026-11-06-readme-presentation.md) | Copy and banner implemented; validation recorded in the plan. |
| Progressive disclosure and document navigation | [Discussion and research](specs/2026-11-09-progressive-disclosure-design.md) | [Navigation plan](plans/2026-11-09-progressive-disclosure.md) | Descriptive cards implemented; adaptive views and continuation pending. |
| Camp startup workflow | [Agreed adoption approach](specs/2026-11-09-progressive-disclosure-design.md#agreed-adoption-approach-superpowers-style-bootstrap) | [Bootstrap plan](plans/2026-11-09-camp-bootstrap.md) | Default user-wide bootstrap and optional project integration implemented and tested; client/model activation trials pending. |
| Release pipeline completion | [Onboarding design](specs/2026-11-05-agent-camp-onboarding-design.md) | [Plan](plans/2026-11-09-release-pipeline.md) | Implementation and local acceptance checks complete; native matrix and publication require CI/owner access. |
| Unified connect and device invitations | [Design](specs/2026-11-30-unified-connect-design.md) | [Plan](plans/2026-11-30-unified-connect.md) | Implemented; full validation and review recorded in the plan. |
| SQLite/PostgreSQL choice | [Design](specs/2026-11-24-postgres-design.md) | [Plan and verification](plans/2026-11-24-postgres.md) | Implemented; verification recorded in the plan. |
| Matt Pocock Skills integration | [Draft design](specs/2026-12-01-matt-pocock-integration-design.md) | — | Native workspace integration proposed; source-reviewed, not implemented. |
| Interactive setup | [Design](specs/2026-12-03-interactive-setup-design.md) | [Plan](plans/2026-12-03-interactive-setup.md) | Bubble Tea wizard and managed source registration implemented locally; verification below. |
| Superpowers integration | [Design](specs/2026-12-01-superpowers-integration-design.md) | [Implementation plan](plans/2026-12-02-superpowers-integration.md) | Local client and upstream source patches implemented; interactive harness validation and pilot pending. |
| Herder.sh integration (historical target) | [Historical design](specs/2026-12-01-herder-integration-design.md) | — | Different product; not the source of the Herdr mod plan. |
| Unified CLI setup | [Design](specs/2026-12-05-unified-cli-setup-design.md) | [Implementation plan](plans/2026-12-05-unified-cli-setup.md) | Proposed server, client and combined setup flows. |
| Herdr mod integration | [Review design](specs/2026-12-05-herdr-document-review-design.md) | [Release plan](plans/2026-12-05-herdr-document-review.md) | Proposed release scope: document review, workspace binding, agent access and installation. |

Plans name their source specification, constraints, interfaces, ordered checklist
steps, verification, and task commit checkpoints. The selected execution workflow
must be used when implementation begins.
