# Herdr Workspace Mod Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Показывать workspace в Herdr и подключать Camp к обычным запускам поддерживаемых агентов.

**Architecture:** Штатный GPUI JavaScript-мод вызывает Camp CLI map/read на выбранной машине.
Отдельный настройщик подключает MCP и начальные инструкции агентов. Панель не управляет
задачами; базовое подключение агентов не зависит от Superpowers.

**Tech Stack:** Herdr/gpui-kit, существующий Go/Cobra CLI, Node built-in test runner для fixtures.
Новых runtime dependencies нет. Реализация пока не поручена.

**Spec:** [Herdr workspace design](../specs/2026-12-02-herdr-mod-integration-design.md).

## Границы и зависимости

- Target: `herdrdev/herdr-app`, source baseline `be056017fb72d48012b5c2074abab6e370cf9686`, 0.1.18.
  Это прежняя интерпретация по упоминанию mods; старый herder.sh spec сюда не применяется.
- Перед реализацией сверить defaults/herdr.d.ts и AGENTS.md установленной версии.
- Camp остаётся workspace engine. Нет ListTasks, launch intents, outcomes dashboard или task statuses.
- Просмотр не требует Git checkout, repo_id, Superpowers или выбранного агента.
- Общий client/map/read из задач 1 и 3 [Superpowers plan](2026-12-02-superpowers-integration.md)
  переиспользуется; его read-only часть может поставляться до checkpoint writers.
- Первый scope Linux/macOS; remote только после проверки CLI и профиля на той машине.
- Credentials не попадают в мод; checking() исключает exec/write, render чистый.
- Никаких изменений серверной модели, обязательной структуры документов или скрытого поиска.
- UI комментариев, уведомления и межагентский мост исключены из текущего scope.
- Поддержка обычных запусков Claude Code/Codex — требование, а не уже подтверждённый API.
  До реализации agent setup выполнить проверку задачи 0.

## Карта файлов

| Путь | Роль |
|---|---|
| `integrations/herdr/mods/camp-workspace/{main,model,transport,tree,document}.js` | Панель workspace |
| `integrations/herdr/mods/camp-workspace/mod.json` | Manifest |
| `integrations/herdr/tests/*.test.mjs` | UI model/transport/install fixtures |
| `installer/workspace/{read,config}.go` | Общий клиент чтения и конфигурация |
| `installer/herdr/install.go`, `camp-cli/herdr.go` | Управляемая установка |
| `integrations/herdr/{README.md,RECIPE.md,compatibility.json}` | Поставка и совместимость |
| `docs/evaluations/herdr-mod-integration.md` | Live evidence |

## Task 0: Проверить нативное подключение обычных запусков

**Files:** `integrations/herdr/compatibility.json`, README,
`docs/evaluations/herdr-mod-integration.md`.

- [ ] Для Claude Code и Codex проверить в текущих исходниках/официальных инструкциях
  штатные MCP config, начальные инструкции, область настройки и обычный запуск в Herdr.
- [ ] Зафиксировать точные файлы/ключи и границы применения, включая работу без репозитория,
  remote profile и продолжение сессии. Не считать tab.new task универсальным startup hook.
- [ ] Выбрать поддерживаемый путь настройки с сохранением чужих entries; не редактировать
  генерируемые AGENTS.md/d.ts, не использовать terminal paste и не патчить plugin cache.
- [ ] Если механизм не подтверждён, отметить agent support blocked и конкретное недостающее
  расширение. UI можно выполнять независимо; всю интеграцию готовой не объявлять.
- [ ] На основании проверки уточнить точные пути/интерфейсы задачи 5a перед её реализацией.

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

## Task 2: Доступ к workspace без репозитория

**Files:** extend `installer/workspace/read.go`, `config.go`, соседние tests;
`camp-cli/workspace.go`, `workspace_test.go`.

**Contract:** ViewBinding = machine, profile, space_id, optional root_document_id.
Это настройка просмотра, не TaskRef и не обязательный repo binding. CLI map/read
используют явные profile/space/document refs из общего контракта, без `--repo`.

- [ ] Проверить discovery пространств без cwd репозитория, отсутствие auto-select,
  отозванный профиль, разные машины с одинаковыми именами, partial coverage.
- [ ] Выбор пространства хранить как несекретные refs настройки мода; профиль проверять
  на выбранной машине. Не копировать credentials и не использовать fallback профиль.
- [ ] `go test ./installer/workspace ./camp-cli -count=1` — RED→GREEN на новых сценариях.
- [ ] Commit: `feat: support repository-independent workspace browsing`.

## Task 3: Дерево пространства

**Files:** create `main.js`, `model.js`, `transport.js`, `tree.js`, `mod.json`
в папке мода; tests `model.test.mjs`, `transport.test.mjs`, `tree.test.mjs`.

**Contract:** View state содержит выбранный binding, раскрытые document IDs,
selected document ID, snapshot/coverage/cursor каждой загруженной ветки и request generation.
`callCamp(host, argv, execFn)` вызывает launcher абсолютным путём с argv-массивом.

- [ ] UI: выбор пространства → дерево → выбор документа. Состояния loading/empty/
  partial/denied/offline различимы; не вводить карточки задач и статусы выполнения.
- [ ] Загрузка map по раскрытию ветки; продолжения через cursor в том же scope.
  Неполный ответ показывает возможность дочитать, а не утверждает отсутствие детей.
- [ ] Fixtures: глубокое дерево, большой список, смена focus во время запроса,
  stale response, invalid JSON, null focus, missing launcher, отсутствие секретов в ошибках.
- [ ] GPUI View использует cx.spawn при !checking(); render ничего не запускает.
  Навигация не создаёт документов и не меняет настройки доступа.
- [ ] `node --test integrations/herdr/tests/{model,transport,tree}.test.mjs` — RED→GREEN.
- [ ] Commit: `feat: display Camp workspace tree in Herdr`.

## Task 4: Чтение документа и навигация

**Files:** create `document.js`, `tests/document.test.mjs`; extend main/model/tree.

**Contract:** DocumentView = document_id, path, revision, content chunks,
read continuation, loading/error. Содержание — обычный документ Camp.

- [ ] Выбор узла вызывает bounded read. Показывать путь, содержимое и revision;
  длинный документ дочитывается по continuation без смешивания версий.
- [ ] Переход к родителю, обновление дерева и повторное открытие выбранного документа.
  Перемещённый документ разрешать по ID; deleted/denied не заменять похожим названием.
- [ ] Tests: revision changed between chunks, partial read, moved/deleted document,
  смена workspace до ответа, пустой документ, текст с разметкой отображается безопасно.
- [ ] `node --test integrations/herdr/tests/document.test.mjs` — RED→GREEN.
- [ ] Commit: `feat: read versioned Camp documents in Herdr`.

## Task 5: Обновление и удалённые пространства

**Files:** extend model/transport/main; tests `refresh.test.mjs`.

- [ ] Явное обновление получает новый snapshot, инвалидирует устаревшие continuations
  и сохраняет selection по ID при наличии доступа. Автообновление пока не требуется.
- [ ] Remote exec только на выбранной машине с проверенным absolute launcher/profile;
  отсутствие профиля и недоступность сервера — видимые ошибки, без локального fallback.
- [ ] Tests: два одинаковых имени space на разных hosts; закрыть/открыть view;
  агент изменил документ → refresh показывает новую версию; stale request не меняет view.
- [ ] Панель не читает ledger и не показывает статус синхронизации задачи. Агент пишет
  независимо от UI; отказ его записи обрабатывается native интеграцией без Outbox.
- [ ] `node --test integrations/herdr/tests/refresh.test.mjs` — RED→GREEN.
- [ ] Commit: `feat: refresh workspace documents across Herdr hosts`.

## Task 5a: MCP и начальные инструкции агентов

**Files:** после задачи 0 — существующие адаптеры `camp-cli/clients/`,
`installer/herdr/` и соседние tests; README/compatibility.json. Точные файлы зависят
от подтверждённых расширений harness; не создавать предполагаемый общий startup hook.

**Contract:** явная настройка для выбранного harness/host добавляет Camp MCP,
рабочие refs пространства/ветки и инструкцию чтения guidance и сохранения результатов.
Рабочая привязка отделена от ViewBinding: просмотр не меняет контекст текущего агента.

- [ ] Preview показывает scope и изменения конфигурации, не credentials. Повторная
  настройка идемпотентна; чужие MCP entries/инструкции сохраняются, edits вызывают conflict.
- [ ] Native bootstrap действует при обычном запуске агента из Herdr, при закрытой панели
  и без обязательного Superpowers. Отдельная кнопка запуска из панели не добавляется.
- [ ] Fixtures: existing config, update/uninstall, changed user instructions, missing
  profile, разные hosts, просмотр другого пространства, продолжение сессии.
- [ ] Запустить targeted tests изменённых adapters и installer; затем live запуск каждого
  заявленного harness. Без live evidence поддержка остаётся неподтверждённой.
- [ ] Commit: `feat: configure native Camp access for Herdr agents`.

## Task 6: Проверки установки и реального UI

**Files:** install tests, README/RECIPE, compatibility.json, evaluation document.

- [ ] Node fixtures: `node --test integrations/herdr/tests/*.test.mjs`.
- [ ] Go: `go build ./...`, `go test -count=1 ./...`, `go vet ./...`;
  race для изменённого concurrent client; `git diff --check`.
- [ ] В изолированном HERDR_APP_HOME установить мод и выполнить `herdr-app check`;
  проверка не вызывает exec/write. Открыть реальное окно отдельно от mock-тестов.
- [ ] Проверить keyboard, dark/light, большие деревья и длинные документы, empty/
  partial/denied/offline, перемещение и удаление выбранного документа.
- [ ] Live local без репозитория и Superpowers: выбрать Camp space, раскрыть ветку,
  прочесть документ. Live remote: профиль на другой подготовленной машине.
- [ ] Отдельный агент пишет документ при закрытом окне; повторное открытие/refresh
  показывает его в дереве. Обычная структура workspace не требует папки tasks.
- [ ] Обычный запуск Claude Code и Codex после настройки: без prompt про Camp агент читает
  правильное пространство/guidance и сохраняет разрешённый документ; повторить при закрытом UI.
  Продолжение сессии сохраняет refs; просмотр другого workspace не перенастраивает агента.
- [ ] Update/uninstall сохраняют изменённый layout, документы, чужие MCP entries и инструкции.
- [ ] Записать версии и screenshots реального UI; при недоступности Herdr отметить
  live check blocked. Публикация не входит в план.
- [ ] Commit: `test: validate Herdr workspace browser`.

## Покрытие и готовность

Spec acceptance 1→1/6; 2→2/3/4/6; 3→3/6; 4→3/6; 5→3/4;
6→2/3/5; 7→5/6; 8→1/6; 9–11→0/5a/6.
Порядок UI: общий read client → 1–5 → 6. Agent setup: 0 → 5a → 6.
Готовность требует и реального workspace UI, и подтверждённого нативного подключения
каждого заявленного агента. Только просмотр дерева не завершает интеграцию.
