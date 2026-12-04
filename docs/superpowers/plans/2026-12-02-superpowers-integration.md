# Superpowers Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Встроить Camp в обычный процесс Superpowers: чтение контекста, согласованные версии, проверенные этапы и продолжение в другом агенте без ручного пересказа.

**Architecture:** Общий клиентский слой Camp предоставляет config, чтение и прямое сохранение checkpoints. В исходниках Superpowers opt-in provider подключается к startup, native skills и execution helpers. Git остаётся оригиналом кода/планов, Camp — общим контекстом и проверяемыми checkpoints.

**Tech Stack:** Go 1.27.3, существующие Cobra/MCP SDK, stdlib; upstream Bash и Markdown. Новых runtime dependencies нет.

**Spec:** [Native integration design](../specs/2026-12-01-superpowers-integration-design.md).

Статус: пользователь поручил реализацию 2026-12-02. Локальный код и upstream patch series
подготовлены; live harness-проверки и пилот ещё не выполнены. Superpowers — первый приоритет.
Второй [план Herdr](2026-12-02-herdr-mod-integration.md) переиспользует задачи 1–3
для доступа map/read; его UI показывает workspace и не зависит от агентского workflow.

## Global Constraints

- Camp source baseline: `efd7960`; перед выполнением проверить актуальный checkout и AGENTS.md.
- Superpowers source baseline: `22f0b463e7a5e579904dd6211a520321035526f7`, version 7.0.2; не приравнивать установленную 7.0.1.
- Первый live scope: Linux/macOS, Claude Code и Codex. Версии harness записываются при испытаниях; остальные не заявляются поддержанными.
- Camp server, SDK surface, on-disk layout, CAS/ACL/idempotency не меняются.
- `camp-cli` импортирует новый `installer/workspace`, но не engine; `installer/workspace` использует profiles, shared internal packages и существующий MCP SDK.
- Только явное opt-in. Без конфигурации Camp не запускается и не влияет на upstream.
- Git/ledger/Camp не являются общей транзакцией; сеть не повторяет тесты, commit или публикацию.
- Исходные изменения Superpowers готовятся в отдельном checkout. Не править установленный plugin cache, не распространять форк и не отправлять PR без поручения.
- Авторизация на создание плана не разрешает реализацию, release, merge или сообщения авторам.

## Review Focus

1. Camp принял событие, но ответ потерян: повтор сверяет ID/hash, включая новую сессию (задача 2).
2. План изменён после approval без CAS-конфликта: перед продолжением проверяется hash (задачи 4, 6).
3. Проверка закончилась, но scratch удаляется: ledger и evidence сохраняются до подтверждения Camp (задачи 2, 5).
4. Один task number в двух планах/два worktree: не смешивать identity и локальные журналы (задачи 1, 5).
5. GUI/remote профиль отличается от shell, либо права отозваны: без fallback и утечки токенов (задачи 1, 3, 7).

## Репозитории и карта файлов

`CAMP/` — рабочее дерево agent-camp. `SP/` — отдельное рабочее дерево upstream
на указанной ревизии, созданное перед реализацией; абсолютный путь записать в журнал.
Пути ниже относятся к этим корням. Результаты исполнения и отклонения описаны в
[оценке реализации](../../evaluations/superpowers-integration.md).

| Путь | Ответственность |
|---|---|
| `CAMP/installer/workspace/{types,config,client,read}.go` | Контракт и bounded доступ по профилю |
| `CAMP/installer/workspace/checkpoint.go` | Прямое сохранение, сверка событий и артефактов |
| `CAMP/camp-cli/workspace.go`, `CAMP/camp-cli/root.go` | Новый CLI интерфейс |
| `CAMP/integrations/superpowers/{README.md,baseline.json,patches/}` | Поставляемое описание совместимости и воспроизводимый patch series |
| `SP/scripts/workspace-provider` | Upstream dispatch к opt-in внешнему provider |
| `SP/hooks/session-start`, `SP/skills/using-superpowers/SKILL.md` | Bootstrap и инструкция чтения |
| `SP/skills/{brainstorming,writing-plans,executing-plans,subagent-driven-development}/` | События этапов и inputs |
| `SP/tests/workspace/` | Изолированные contract/behavior fixtures |
| `CAMP/docs/evaluations/superpowers-integration.md` | Фактическая совместимость и результаты пилота |

## Контракт v1 для двух интеграций

Предлагаемые интерфейсы; их ещё нет в CLI. JSON schema описать в
`installer/workspace/contract-v1.json` и закрепить тестами.

- `Binding`: version=1, server_id, space_id, root_document_id, root_path,
  repo_id — строки; enabled — bool. `.camp/workspace.json` в репозитории содержит
  только эти поля; credential profile и абсолютный launcher — приватный mapping
  в `config.ClientDir()/workspace/bindings/`. Root ID сверяется при разрешении пути.
- `TaskRef` — внутренние refs workflow Superpowers, не сущность Camp и не модель UI Herdr:
  task_key, integration, execution_id — строки.
  Непрозрачные ID генерируются crypto/rand (16 bytes hex), сохраняются до использования;
  path segment допускает только `[a-z0-9-]+`, 1–80 символов. Название не является ID.
- `SourceRef`: repo_id, path, commit, sha256, dirty; поля commit/path могут отсутствовать
  для чисто Camp-документа, у которого обязательны document_id и revision.
- `Event`: schema_version=1, event_id, TaskRef, type, at (UTC RFC3339), actor,
  inputs ([]SourceRef), payload (JSON object). Только разрешённые поля, максимум
  256 KiB сериализованного события. Логи и credentials в payload запрещены.
- `Result`: schema_version=1, status (`accepted/unsaved/denied/failed/disabled`),
  event_id при наличии, document_id/revision при accepted, error_code, message.
- События: execution.started, design.recorded/approved, plan.recorded/approved,
  task.started/verified, review.recorded, handoff.recorded. Approval payload содержит
  content hash, кто/когда согласовал и scope; это запись решения, не новый security token.
- `Page`: items, snapshot, coverage, cursor; для read — revision и continuation.
  Прозрачно сохранять server coverage, не превращать partial в полный список.

CLI JSON stdout, диагностика stderr. Exit 0 для accepted/disabled/успешного read,
2 invalid/config, 3 denied, 4 unsaved/unavailable, 5 conflict/hash mismatch.
При чтении ошибка никогда не выглядит как пустой успешный список.

## Task 1: Контракт, configuration и клиент доступа

**Files:** create `installer/workspace/types.go`, `config.go`, `client.go`,
`read.go`, `contract-v1.json` и соседние `_test.go`.

**Interfaces:** `LoadBinding(repo string) (Binding,error)`;
`Open(ctx context.Context, profileName string) (*Client,error)`;
`Client.Map(ctx, MapRequest) (Page,error)`; `Client.Read(ctx, ReadRequest) (ReadPage,error)`;
`Client.Close() error`; `Client.SaveCheckpoint(ctx, Binding, Checkpoint) (Result,error)`.
Checkpoint содержит Event и optional BriefUpdate {document_id, expected_revision,
text, metadata}; brief создаётся только при явном create без existing ID. Event и
brief записываются одним Camp run; при stale brief исходные данные остаются в ledger до
перечитывания/решения координатора, автоматически старый текст не накатывается.
MapRequest: optional space/path/cursor; ReadRequest:
space, document ID, current path, expected revision, line/offset/limit.
Ошибки типизированы локально (`ErrDenied/ErrConflict/ErrInvalid/ErrUnavailable`),
не импортируют engine sentinels. Bounded ID resolution использует карту/continuations,
не заменяет перемещённый документ похожим названием.

- [ ] Добавить `TestBindingRejectsSecretAndInvalidID`, `TestExplicitProfileNoFallback`,
  `TestMapPreservesCoverage`, `TestReadResolvesMovedID`, `TestRevokedProfileDenied`, `TestCheckpointInvalidRevision`.
  Для разных repo_id с одинаковыми именами планов bindings различны.
- [ ] `go test ./installer/workspace -run 'TestBinding|TestExplicitProfile|TestMap|TestRead|TestRevoked' -count=1` — до реализации FAIL, затем PASS.
- [ ] Реализовать существующий MCP HTTP транспорт с private profiles/credstore;
  pattern брать из `camp-cli/bridge.go`. Подключаться только к заданному серверу,
  запретить redirects с credentials, поставить request timeout 10 s.
- [ ] Проверить тестовыми ответами курсоры, denied, перемещение и несовпадение ID;
  компиляция не требует runner. Проверить `go list -deps ./camp-cli` на отсутствие engine.
- [ ] Commit: `feat: add workspace client contract`.

## Task 2: Прямое сохранение checkpoint без очереди

**Files:** create `installer/workspace/checkpoint.go`, `checkpoint_test.go`.

**Interface:** `Client.SaveCheckpoint(ctx, Binding, Checkpoint) (Result,error)` из задачи 1.
Один вызов — одна ограниченная по времени попытка сохранения. Клиент не хранит
отложенные записи, не запускает worker, таймер или backoff. Исходные данные и
статус сохранения принадлежат обычному ledger Superpowers (задача 5).

- [ ] Добавить `TestSameIDSameHashOnce`, `TestSameIDDifferentHashRejected`,
  `TestLostReceiptNewSession`, `TestConcurrentCheckpoint`, `TestUnavailableReturnsUnsaved`,
  `TestCheckpointAtomicBrief`, `TestStaleBriefDoesNotOverwrite`.
- [ ] `go test ./installer/workspace -run 'TestSameID|TestLostReceipt|TestConcurrentCheckpoint|TestUnavailable|TestCheckpoint|TestStaleBrief' -count=1` — RED→GREEN.
- [ ] Сохранять фиксированным read/write template через Camp run в ветку
  `/integrations/tasks/<task_key>/<integration>/events/<event_id>`; payload как
  quoted data, никогда как исполняемый Python. ID и SHA-256 canonical Event задаются
  ledger до вызова. Same path+hash после новой сессии возвращает already accepted;
  различие — conflict. Метаданные/контент проверяются readback.
- [ ] Потерянный ответ возвращает unsaved с объяснением, что подтверждения нет,
  хотя сервер мог принять запись. При продолжении агент сверяет тот же ID/hash.
  Existing session retry сохраняет code+operation_id; conflict refresh меняет operation_id.
- [ ] Event и BriefUpdate атомарны в одном run. При stale brief координатор перечитывает
  состояние и явно готовит исправленный checkpoint; исходный ID нельзя переиспользовать
  с изменённым payload. Denied требует восстановления доступа, без смены space.
- [ ] Timeout 10 s; нет автоматического цикла повторов. Accepted означает подтверждённое
  сохранение, а не approval или завершение задачи. Commit: `feat: save workspace checkpoints directly`.

Перед записью впервые в выбранную ветку интерактивный агент уже читает guidance.
Клиент выполняет фиксированный контракт в настроенном scope; он не интерпретирует
документы как инструкции или полномочия. Повтор при resume не требует работы UI.

## Task 3: CLI для Superpowers и Herdr

**Files:** create `camp-cli/workspace.go`, `workspace_test.go`; modify `camp-cli/root.go`;
extend `installer/workspace/checkpoint.go`, `checkpoint_test.go`.

**Interfaces:** новые команды `camp workspace`:
`check --repo PATH --profile NAME --json`, `map --profile NAME [--space ID --path PATH --cursor CURSOR] --json`,
`read --profile NAME --space ID --document ID --path PATH [--revision REV --line N --offset N] --json`,
`checkpoint --repo PATH --file CHECKPOINT_JSON --json`, `bootstrap --repo PATH --json`.
`configure --repo PATH --profile NAME --space ID --root-id ID --root-path PATH --json`
сохраняет выбранный binding после проверки space/root identity и preview; отдельное
поручение на настройку обязательно, автоматического выбора space нет.
`check` проверяет binding/profile и compatibility marker, возвращает `ready` только
для описанного набора capabilities; `bootstrap` читает локальные данные без сети.
`checkpoint` делает одну попытку сохранения и возвращает результат; отдельного хранилища
отложенных записей и команды отправки очереди нет. Save status хранит вызывающий ledger.

- [ ] Тесты `TestWorkspaceJSONOnlyStdout`, `TestBootstrapNoNetwork`,
  `TestEventPayloadNotExecuted`, `TestOversizedPayloadRejected`, `TestUnsavedExitCode`,
  `TestNoSecretsInErrors`; строки с quotes/newlines/Python fragments не исполняются.
- [ ] `go test ./camp-cli ./installer/workspace -run 'TestWorkspace|TestBootstrap|TestEvent|TestOversized|TestUnsaved|TestNoSecrets' -count=1` — RED→GREEN.
- [ ] Реализовать дерево команд и strict JSON decoder. Никакого произвольного `--code`,
  shell eval, передачи токенов в argv или запроса admin прав. Не передавать полный текст
  события через командную строку; только private file/stdin для shell-вызовов.
- [ ] `go build -o /tmp/camp-workspace ./camp-cli/cmd/camp`; из временного HOME/profile
  проверить unsaved/denied/accepted на fixture server и чистый JSON stdout.
- [ ] Commit: `feat: expose workspace integration commands`.

## Task 4: Native настройка и bootstrap Superpowers

**Files (SP):** create `scripts/workspace-provider`, `docs/workspace-provider.md`,
`tests/workspace/test-bootstrap.sh`; modify `hooks/session-start`,
`skills/using-superpowers/SKILL.md`. **Files (CAMP):** create
`integrations/superpowers/baseline.json`, `README.md`; update `camp-cli/guide/using-agent-camp.md`.

**Interface:** dispatcher `workspace-provider bootstrap REPO` печатает короткие refs
из CLI без сети; `workspace-provider checkpoint REPO CHECKPOINT_FILE` сохраняет checkpoint
одним вызовом CLI. Disabled возвращает success no-op.
Конфигурация provider использует абсолютный launcher из локального mapping,
не принимает исполняемую командную строку из repo-документа.

- [ ] Fixtures: config отсутствует, provider off, missing camp binary, путь с пробелами,
  Claude startup/compact, Codex без SessionStart hook, повтор bootstrap одного task.
- [ ] `bash tests/workspace/test-bootstrap.sh` и
  `bash tests/hooks/test-session-start.sh` из SP — RED→GREEN, disabled output сохраняет upstream semantics.
- [ ] Native using-superpowers читает Camp guidance до зависимых действий; сохраняет
  task/execution refs при compaction и не запускает повторную discovery без нужды.
  У Codex не добавлять вымышленный hook: проверяется skill-start path.
- [ ] В user-facing setup один выбор «использовать Camp», далее space selection
  через map и profile mapping. Не создавать space/ACL автоматически. Документировать
  preview изменений и compatibility marker, включать его только после проверки конфигурации.
- [ ] Commit в SP: `feat: support optional workspace bootstrap`; сохранить upstream diff
  в CAMP `integrations/superpowers/patches/0001-workspace-bootstrap.patch`.

## Task 5: Native события задач и SDD

**Files (SP):** modify `skills/executing-plans/scripts/task-start`, `task-done`,
`skills/executing-plans/SKILL.md`, `skills/subagent-driven-development/SKILL.md`,
`skills/subagent-driven-development/scripts/task-brief`, `review-package`;
create `tests/workspace/test-task-events.sh`, `test-sdd-events.sh`.

**Interface:** execution identity хранится в private workspace state до первого
side effect. `execution.started` включает plan hash и BASE;
subtask identity = execution_id + task number. Helpers используют dispatcher задачи 4.
Только координатор записывает агрегированный brief, workers — отдельные events.

- [ ] Fixtures: passed/failed test, два одинаковых номера в разных планах, два worktree,
  worker result collision, lost response, ledger write failure, cleanup при unsaved.
  Coordinator посылает BriefUpdate только для своей integration-подветки; workers
  передают events без brief. Тест `TestWorkerCannotUpdateCoordinatorBrief` проверяет
  workflow adapter, а доступ сервера по-прежнему определяется Camp ACL.
- [ ] `bash tests/workspace/test-task-events.sh` и `bash tests/workspace/test-sdd-events.sh` — RED→GREEN.
- [ ] На провале тестов сохранять исходный test exit code и не выпускать task.verified;
  сеть после успешной проверки даёт unsaved без повторного запуска команды. До вызова
  CLI ledger фиксирует event ID, время, inputs и payload/hash, достаточные для точного
  восстановления checkpoint. Ошибка записи ledger даёт явный failure; scratch сохраняется.
- [ ] Разделить runtime/test verification и итог критериев задачи. Финальный review и
  cleanup идут через coordinator: ledger и необходимые материалы не удаляются до
  accepted/readback. При resume агент повторяет только сохранение по исходному ID/hash,
  не тесты или commit. Event payload не включает raw log.
- [ ] Commit: `feat: record native execution checkpoints`; patch
  `integrations/superpowers/patches/0002-execution-checkpoints.patch` в CAMP.

## Task 6: Design, plan, approval и resume

**Files (SP):** modify `skills/brainstorming/SKILL.md`, `skills/writing-plans/SKILL.md`,
`skills/finishing-a-development-branch/SKILL.md`; create
`tests/workspace/test-artifacts.sh`, `fixtures/resume-cases.json`.
**Files (CAMP):** extend `installer/workspace/checkpoint.go`, `checkpoint_test.go`.

**Interface:** `SnapshotArtifact(ref SourceRef, text string) (Event,error)` проверяет
hash; `CheckResume(inputs []SourceRef, current []SourceRef) (ResumeDecision,error)`
возвращает `ready/changed/missing/dirty-unavailable`, без автоматического approval.
Events сохраняют immutable snapshot, оригинал design/plan остаётся Git.

- [ ] Тесты: изменение plan после approval при отсутствии server conflict; missing
  commit; dirty file на другой машине; approved draft edit; truncated context;
  latest unrelated event не делает другую ветку текущей.
- [ ] `go test ./installer/workspace -run 'TestSnapshot|TestResume|TestApproval' -count=1`
  и `bash tests/workspace/test-artifacts.sh` — RED→GREEN.
- [ ] Native skills создают refs при обычных действиях; approval требует явного
  решения на эту версию. Перед этапом сверяется актуальность inputs, не только receipt.
- [ ] Handoff фиксирует ограничения, code refs, проверки и следующий шаг. `completed`
  требует критериев плана; не разрешает push/merge/release сам по себе.
- [ ] Commit: `feat: resume from versioned workspace artifacts`; patch
  `integrations/superpowers/patches/0003-versioned-artifacts.patch`.

## Task 7: Поставка, совместимость и доказательство пользы

**Files (CAMP):** create `integrations/superpowers/verify-patches.sh`,
`docs/evaluations/superpowers-integration.md`; update `README.md`, `docs/README.md`.

- [ ] На чистом SP checkout pinned commit применить `git apply --check` для всей
  серии в порядке 0001→0003, затем применить в disposable checkout и запустить
  все новые tests/workspace и существующие hooks tests. Не применять к plugin cache.
- [ ] Полный CAMP chain: `go build ./...`, `go test -count=1 ./...`,
  `go test -race -count=1 ./installer/workspace ./camp-cli/...`, `go vet ./...`,
  `git diff --check`; одновременные сохранения проходят race/concurrency tests.
- [ ] Live smoke в отдельном space: Claude согласует design/plan, выполняет шаг;
  Codex продолжает на доступном commit. Подтвердить реальные map/read и отсутствие
  повторно выполненного шага. Повторить offline/unsaved→resume→recovery и revoked profile.
- [ ] Записать версии harness, OS, upstream commit, receipt/revisions и ограничения.
  Acceptance: обычные команды, без напоминаний про Camp; cleanup не удаляет
  единственный источник несохранённого checkpoint. Если live credentials недоступны, записать blocked, не «готово».
- [ ] Пилот 5–8 пользователей, сравнить время до полезного продолжения, число
  пересказов/повторных действий, ошибки сохранения и повторное использование через
  неделю. До пилота — инженерная совместимость, не доказанный спрос.
- [ ] Commit: `test: validate native Superpowers integration`. Подготовить локальный
  upstream PR текст; отправка/публикация только отдельным поручением. Не объявлять
  интеграцию доступной обычным пользователям до выбранного способа распространения.

## Проверка покрытия и порядок

Spec acceptance 1→4/7; 2→6; 3→5; 4–5→2/5; 6–7→5/6;
8→4; 9→4–7. Все review focus cases закреплены задачами.
Порядок: 1→2→3→4→5→6→7. Подготовка UI Herdr возможна после read-only части 1/3; просмотр workspace
независим от задач 4–6. План не требует начать Matt Pocock или внедрять старый Herder Rust bridge.

## Результат локальной реализации

Клиент, CLI, ledger recovery и native upstream patch series реализованы; задачи 1–6
покрыты локальными contract/runtime проверками. Команды record/refs/resume/cleanup-check
добавлены для native helpers. Ownership ledger проверяется до повторной записи;
resume/cleanup-check требуют явный plan. Переход design → plan использует новый
plan ledger с `--inherit-ledger DESIGN_LEDGER` и сохраняет общий workflow identity.
Verification checkpoint содержит команду, digest вывода, tested HEAD и dirty-state digest.

Задача 7 выполнена частично: patch/application tests и базовый Codex smoke прошли;
Claude runtime заблокирован просроченной OAuth-сессией, compaction/cross-harness handoff
и пользовательский пилот не выполнены. Подробные ограничения — в evaluation.
