# Herdr Mod Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Установить Camp как штатный мод Herdr: выбрать workspace/задачу, продолжить её в агенте и увидеть подтверждённый результат без ручного пересказа.

**Architecture:** GPUI JavaScript-мод вызывает Camp CLI на выбранной машине и штатный запуск Herdr с первым сообщением. Camp CLI владеет bindings/launch intents; агентская интеграция Superpowers владеет checkpoints/outcomes. Закрытое окно не останавливает сохранение.

**Tech Stack:** JavaScript API Herdr/gpui-kit, существующий Go/Cobra CLI Camp, Node built-in test runner только для unit tests. Никаких Node APIs в моде и новых runtime dependencies.

**Spec:** [Herdr mod design](../specs/2026-12-02-herdr-mod-integration-design.md).

Статус: план для обзора. Точный target выведен из уточнения пользователя про моды:
`herdrdev/herdr-app`, не `herder-sh/herder`. Старый Herder spec — не источник
этого плана. При иной целевой программе исполнение этого плана не начинать.

## Global Constraints

- Source baseline Herdr: `be056017fb72d48012b5c2074abab6e370cf9686`, app 0.1.18.
- Авторитетный API: `defaults/herdr.d.ts`, `defaults/AGENTS.md` и live type files
  установленной версии. Читать их перед реализацией; не менять generated files.
- Без форка ядра, без Rust daemon bridge, без предположений о journal API другого Herder.
- Первые агенты — Claude Code/Codex с интегрированной сборкой Superpowers и Camp MCP.
- Linux/macOS, затем remote Linux/macOS после preflight. Windows/WSL не объявлять
  поддержанными без отдельного подтверждения Camp launcher и путей.
- Task key общий с Superpowers; мод не меняет чужие approvals/verification.
- `run('tab.new', ...)` возвращает null: это запрос запуска, не receipt процесса.
- `checking()` исключает exec/write/launch из init. Render — чистое описание UI.
- Credentials только в Camp profile на нужной машине; мод не содержит bearer tokens.
- Сохранение evidence выполняет агентский путь, не close() UI и не status терминала.

## Зависимости и граница исполнения

Задачи 1–3 [Superpowers plan](2026-12-02-superpowers-integration.md) предоставляют
Binding, TaskRef, Event, SourceRef, Page, Result и CLI check/map/read/checkpoint.
Отдельной очереди сохранения нет. UI можно делать на fixtures; live launch/result
требует завершённых задач 4–6 Superpowers plan. Нативный UI не требует согласования
с авторами Herdr, но выбранный Superpowers build остаётся явной зависимостью.

## Review Focus

1. Focus сменился во время async чтения/launch: действие остаётся на явно выбранной машине и задаче (задачи 2–4).
2. Несколько копий мода и двойной клик: один launch intent, без автоматического дубля вкладки (задачи 2, 4).
3. Проверка мода запускает init: side effects полностью выключены в checking() (задача 3).
4. Agent done без evidence или окно закрыто: состояние результата не выдумывается (задачи 4–5).
5. Update/uninstall встречает пользовательские edits и несохранённые локальные результаты: не удалять их (задачи 1, 6).

## Карта файлов

Все пути ниже — в agent-camp. Внешний Herdr checkout нужен как read-only reference.

| Путь | Роль |
|---|---|
| `integrations/herdr/README.md`, `RECIPE.md`, `compatibility.json` | Установка и baseline |
| `integrations/herdr/mods/camp-workspace/{main,model,transport,launch}.js` | Native UI, state, CLI adapter, запуск |
| `integrations/herdr/mods/camp-workspace/mod.json` | Manifest Herdr |
| `integrations/herdr/tests/{model,transport,launch,install}.test.mjs` | Pure/mock unit tests |
| `installer/workspace/{tasks,launch}.go`, соседние tests | Задачи и persistent launch intent |
| `camp-cli/workspace.go`, `workspace_test.go` | Дополнительные CLI subcommands |
| `installer/herdr/install.go`, `install_test.go` | Управляемая установка и удаление мода |
| `camp-cli/herdr.go`, `herdr_test.go`, `root.go` | Команды установки/preview |
| `docs/evaluations/herdr-mod-integration.md` | Live UI, remote и acceptance evidence |

## Task 1: Установка мода без изменения shipped интерфейса

**Interfaces:** `herdr.Install(home string, packageDir string, dryRun bool) (InstallPreview,error)`;
`herdr.Uninstall(home string, dryRun bool) (InstallPreview,error)`.
InstallPreview содержит managed files, create/update/conflict и не содержит secrets.
CLI: `camp integration herdr install --home PATH [--print]`, `uninstall --home PATH [--print]`.
Вызов сам по себе должен быть явно выбранным действием пользователя; не автозапуск из mod init.

**Files:** create `installer/herdr/install.go`, `install_test.go`, `camp-cli/herdr.go`,
`herdr_test.go`, `integrations/herdr/{README.md,RECIPE.md,compatibility.json}`;
modify `camp-cli/root.go`. Manifest поставляемого мода подготавливается здесь,
проверяемый UI добавляется в задаче 3.

- [ ] Тесты `TestHerdrInstallPreviewNoWrites`, `TestHerdrInstallPreservesUserFiles`,
  `TestHerdrUpdateDetectsEdits`, `TestHerdrUninstallKeepsSourceRecords`, `TestHerdrNameCollision`.
- [ ] `go test ./installer/herdr ./camp-cli -run 'TestHerdr' -count=1` — RED→GREEN.
- [ ] Добавлять собственную папку `mods/camp-workspace/`; управляемый manifest с hashes
  хранить отдельно от shipped state. При занятости чужим модом не overwrite:
  предложить явное другое имя и согласованно заменить ссылки. При собственных edits — conflict.
- [ ] Для размещения панели клонировать пользовательский layout штатным способом
  после проверки live command schema; не редактировать `defaults`, `frame/`,
  generated AGENTS.md/d.ts или существующий layout. Если GUI недоступен, установить
  мод и выдать точное действие добавления панели, не менять случайный layout offline.
- [ ] Uninstall показывает список, удаляет только неизменённые управляемые файлы;
  altered files, ledger и исходные материалы сохраняются. Commit: `feat: install Herdr workspace mod safely`.

## Task 2: Task list и durable launch intents

**Files:** create `installer/workspace/tasks.go`, `launch.go`, `tasks_test.go`,
`launch_test.go`; extend `camp-cli/workspace.go`, `workspace_test.go`.

**Interfaces:** `ListTasks(ctx, Binding, cursor string) (Page,error)`;
`PrepareLaunch(ctx, Binding, TaskRef, agent string) (LaunchIntent,error)`;
`LaunchStatus(ctx, Binding, launchID string) (LaunchState,error)`.
LaunchIntent: launch_id, execution_id, task_key, input_refs, prompt (строка refs),
repo_id, expected repo path, selected agent, created_at; без credentials.
LaunchState: prepared/requested/started/unknown, отдельно outcome_state/sync_state.
`started` требует accepted execution.started от агента с совпадающим launch_id.
Task list читает integration brief/cards и refs; пустая задача без brief показывает
непрозрачный task_key. Нельзя считать, что вся история events просканирована: полный
coverage/cursor передаётся UI, а completion берётся только из явного outcome.

CLI: `camp workspace tasks --repo PATH [--cursor CURSOR] --json`;
`prepare-launch --repo PATH --task ID --agent claude-code|codex --json`;
`launch-status --repo PATH --launch ID --json`.
Добавить `mark-launch-requested --repo PATH --launch ID --json` для записи перед
побочным действием UI; тот же intent не выдаётся повторно как безопасный fresh launch.

- [ ] Тесты `TestLaunchIntentSurvivesRestart`, `TestLaunchDoubleClick`,
  `TestLaunchSameNameDifferentMachine`, `TestLaunchRequiresAgentReceipt`,
  `TestTaskListCoverage`, `TestLaunchRejectsChangedInputs`.
- [ ] `go test ./installer/workspace ./camp-cli -run 'TestLaunch|TestTaskList' -count=1` — RED→GREEN.
- [ ] Intent хранится в private state рядом с binding до вызова Herdr;
  параллельный prepare одной active задачи возвращает существующий незавершённый
  intent. Новый независимый execution создаётся только отдельным явным действием.
- [ ] Prompt содержит task_key, execution_id, launch_id и refs, требует native
  Superpowers bootstrap и чтения guidance; не выгружает документы и скрытый контекст.
  Никакого server-generated shell command. Task selection не берёт первый space.
- [ ] Existing launch без started после timeout становится unknown, не failed-с-разрешением-на-retry.
  Пользователь сверяет вкладки до нового запуска. Commit: `feat: prepare persistent workspace launches`.

## Task 3: Native панель Camp

**Files:** create `integrations/herdr/mods/camp-workspace/main.js`, `model.js`,
`transport.js`, `mod.json`, `integrations/herdr/tests/model.test.mjs`, `transport.test.mjs`.

**Interfaces:** `createModel(bindingKey)`; `reduce(model, action)` — pure functions;
`callCamp(host, argv, execFn) -> Promise<Result|Page>`; host = machine, cwd,
absolute launcher. Аргументы массивом, не shell interpolation. UI сначала показывает
not-configured/loading/tasks/denied/offline, затем карточку selected task и last outcome.

- [ ] `node --test integrations/herdr/tests/model.test.mjs integrations/herdr/tests/transport.test.mjs`
  сначала FAIL: stale response после смены focus, invalid JSON, nonzero exit,
  null focus, pagination, missing launcher, credential text never echoed.
- [ ] Implement import из `herdr`: spaces/focused/exec/knownAgents/checking/window;
  GPUI View init вызывает async cx.spawn только если !checking(). Render не пишет,
  не запускает процессы и не читает сеть.
- [ ] UI показывает Camp и Herdr пространства раздельно. Binding выбирается
  пользователем по доступной map; profile и root ID проверяются CLI. Для конфигурации
  вызывать предусмотренный configure workflow, не писать токены в shared/localStorage.
- [ ] Задать request generation ID: ответ старого host/task не обновляет новый view.
  Max один запрос на copy и coalescing refresh; external polling 10 s только при
  visible window, native model data не опрашивать. Большие списки paginated.
- [ ] `herdr-app check integrations/herdr/mods/camp-workspace` — PASS без side effects;
  Node tests — PASS. До доступности приложения статически отметить blocked,
  не подменять native check mock-тестом. Commit: `feat: add native Camp panel for Herdr`.

## Task 4: Запуск/продолжение из панели

**Files:** create `integrations/herdr/mods/camp-workspace/launch.js`,
`integrations/herdr/tests/launch.test.mjs`; extend main/model/transport.js.

**Interface:** `launchTask(selection, intent, api) -> Promise<LaunchViewState>`;
selection immutable: machine, herdr_space_id, repo folder, task_key, chosen program.
`api` supplies exec, knownAgents, run; реальные Herdr функции передаются только в UI.

- [ ] Тесты: two clicks → one tab.new; focus change; changed task refs; uninstalled
  agent; unknown after run; missing Camp profile on remote; unsupported Windows path.
- [ ] `node --test integrations/herdr/tests/launch.test.mjs` — RED→GREEN.
- [ ] Preflight через `exec(absoluteCamp, ['workspace','check',...],{cwd,on})`,
  проверить Camp MCP и integration marker для выбранного harness; knownAgents
  определяет installed argv. Не использовать program name как shell string.
- [ ] prepare intent → persist requested → `run('tab.new',{space,folder,argv,task:intent.prompt})`.
  Никакого `hc send` в произвольную активную shell. До execution.started UI показывает
  requested, даже если API вернул null без ошибки. Автоматический повтор запрещён.
- [ ] Existing обычный terminal не присоединяется по названию/cwd. Для подключения
  старой задачи пользователь выбирает её в панели и создаёт новое продолжение;
  внутренние native child sessions наследуют refs из Superpowers task brief.
- [ ] Commit: `feat: launch agents with Camp task context`.

## Task 5: Outcomes, закрытое окно и удалённые машины

**Files:** extend `installer/workspace/launch.go`, `launch_test.go`, mod model/main;
create `integrations/herdr/tests/outcomes.test.mjs`.

**Interfaces:** `OutcomeView`: accepted artifacts/refs, observed_at, outcome_state,
process_observation (optional, не авторитетный итог), sync_state. Содержание
читается через профиль выбранной машины и ACL, не из shared.json.

- [ ] Tests: idle/done без outcome остаётся unknown; out-of-order accepted artifacts
  не меняют другую ветку; UI closed → агент пишет → новый view читает outcome;
  remote disconnected/denied; same display name on two hosts.
- [ ] `node --test integrations/herdr/tests/outcomes.test.mjs` и
  `go test ./installer/workspace -run 'TestLaunch|TestOutcome' -count=1` — RED→GREEN.
- [ ] Не использовать close() для сохранения. Native Superpowers вызывает общий CLI
  на checkpoint; при сбое сохраняет ledger/материалы и повторяет сохранение при resume.
  Без работающего агента автоматического повтора нет; закрытие UI не мешает агенту.
- [ ] Remote exec только `on: selectedSpace.machine`, cwd из проверенной selection;
  per-host profile/absolute launcher проверены на месте. Нельзя копировать токен
  с локальной машины. Missing code/commit блокирует зависимое продолжение.
- [ ] Показать last accepted timestamp; sync_state — confirmed/unconfirmed/unknown.
  Unconfirmed требует явного свидетельства из ledger выбранного execution; без доступа
  к ledger показывать unknown, не выводить успешную синхронизацию из старого Camp event. Неизвестность runtime
  не скрывается. Commit: `feat: show verified task outcomes across Herdr sessions`.

## Task 6: Проверки установки, UI и совместимости

**Files:** `integrations/herdr/tests/install.test.mjs`, `RECIPE.md`, README,
`compatibility.json`, `docs/evaluations/herdr-mod-integration.md`.

- [ ] Node tests всех модулей: `node --test integrations/herdr/tests/*.test.mjs`.
  Fixtures/mock API не используют импорт реального herdr в Node.
- [ ] Go chain: `go build ./...`, `go test -count=1 ./...`,
  `go test -race -count=1 ./installer/workspace ./installer/herdr ./camp-cli/...`,
  `go vet ./...`, `git diff --check`.
- [ ] Изолированный HERDR_APP_HOME: установить, `herdr-app check <installed mod>`,
  открыть реальное окно. Проверить dark/light, keyboard, empty/loading/denied,
  большие списки и async updates; `herdr-app shot /tmp/camp-herdr.png` и осмотр.
  CLI check не является полной UI-проверкой.
- [ ] Live local: обычный пользователь выбирает задачу, запускает Claude, закрывает
  окно, получает accepted handoff; после открытия продолжает в Codex. Подтвердить
  реальные Camp reads, входные версии, отсутствие повторного шага.
- [ ] Live remote: вторая подготовленная Linux/macOS машина; no-profile/denied,
  no-code, recovery и одинаковые названия spaces. Реальные версии записать в матрицу.
- [ ] Update/uninstall после ручной правки layout/mod: конфликты показаны, данные
  и исходные записи/материалы сохранены. `checking()` не создаёт ни процесс, ни launch intent.
- [ ] Commit: `test: validate Herdr mod installation and handoff`. Поставляемая папка
  содержит README/RECIPE/mod/assets; preview.png добавляется только после live UI.
  Публикация в registry/репозитории — отдельное поручение, не часть этих действий.

## Покрытие и готовность

Spec acceptance 1→1/6; 2→2/4; 3→5/6; 4→3/6; 5→2/4/5;
6→3/5/6; 7→3; 8→1/6. Все review focus cases имеют проверку.
Порядок: Superpowers 1–3 → Herdr 1–3; затем Superpowers 4–6 → Herdr 4–6.
Готовность: установленный native мод + working agent integration + live evidence.
Панель с кнопкой отправки текста сама по себе не считается выполненным планом.
