# PRODUCT-BASELINE — чистое подключение и первый полезный сценарий Agent Camp

Дата: 2026-12-27, обновлено 2026-12-28. Ветка: `codex/product-polish`, базовый коммит `6ee528a676b21113c49c81aacb21cbbab7222fad` (основа `origin/main`). Продуктовая цель: новый пользователь без разработчика подключает существующий Camp к Hermes или Codex и за 10 минут сохраняет знание, затем в новой сессии находит и использует его; данные и доступ сохраняются после перезапуска и поддерживаемого обновления.

## 1. Что проверено и где границы

Проверка выполнена в Linux-песочнице на локальном тестовом сервере, собранном из этой рабочей копии (`camp` и `camp-server`, версия `dev`, код уровня `main`/v0.4.3). Для проверки обновления отдельно использован установленный `camp-server v0.4.2`. Все профили, данные и серверы — только в `/root/.hermes/cache/scratch/camp-polish-lab`; реальные `HOME`, `CODEX_HOME`, `HERMES_HOME`, production-сервер и их данные не изменялись и не читались. Секреты в отчёт не включены.

Не проверено и не выдавать за проверенное:

- живая сессия Hermes с моделью (нет авторизации провайдера; проверен только `hermes mcp test agent-camp`);
- живая сессия Codex с моделью (в изолированном `CODEX_HOME` `codex login status` = `Not logged in`; реальный `auth.json` не копировался);
- чистое устройство macOS, установка через `npm`/`npx`, Herdr Desktop;
- production-сервер, `camp update`, миграции и обновление npm-пакета; проверена только замена бинарника сервера на тех же данных;
- время пользователя целиком. Ниже приведено время выполнения команд в лаборатории, а не время человека.

## 2. Краткий итог

Машинный путь работоспособен: `camp connect` → `camp doctor --write` → MCP `map`/`start`/`run` (запись знания) → новый процесс-сессия → `map`/`read`/`write` с использованием сохранённого маркера. Перезапуск сервера сохраняет документ и доступ; замена сервера v0.4.2 → v0.4.3 на тех же данных сохраняет документ и credential устройства; закрытое пространство не попадает в discovery, а `map`/`start` по нему возвращают `access denied`.

Порог 10 минут **не подтверждён**: измерены только секунды на команды в лаборатории; живые приложения и чистое устройство не проверены. Главное подтверждённое препятствие — `camp connect` завершался словами “connected” без понятного разделения «доступ проверен» и «клиент ещё не перезагружен»; в этой итерации оно исправлено (раздел 6). Второй проход (раздел 8) закрыл ещё два поведенческих дефекта: потерянные ошибки SDK внутри `run` и невосстановимый конфликт. Второе — приглашение на закрытый сервер требует ручного переноса кода длиной 101 символ; это продуктовое решение, а не исправление в этой итерации. Третий проход (раздел 9) закрыл три P2-регрессии, подтверждённые независимым review; четвёртый (раздел 10) добавил адаптеры GitHub Copilot (VS Code) и Windsurf уровня configuration-tested — живые IDE-сессии не проверены.

## 3. Сценарии, команды и наблюдения

Общие команды запуска тестового сервера (lab):

```bash
export LAB=/root/.hermes/cache/scratch/camp-polish-lab
export CAMP_CONFIG=$LAB/server/camp.json CAMP_CLIENT_CONFIG_DIR=$LAB/server/.config/camp
$LAB/bin/camp-server setup --open-registration
$LAB/bin/camp-server serve            # 127.0.0.1:18090
```

Изолированный профиль клиента:

```bash
export HOME=$LAB/hermes-home USERPROFILE=$HOME XDG_CONFIG_HOME=$HOME/.config
export CAMP_CLIENT_CONFIG_DIR=$HOME/.config/camp HERMES_HOME=$HOME/.hermes
printf '# Test device identity\n' > $HOME/.hermes/SOUL.md
$LAB/bin/camp connect hermes --server http://127.0.0.1:18090
$LAB/bin/camp doctor --profile 127-0-0-1-18090 --write
```

| Сценарий | Ожидаемый результат | Выполненные команды и наблюдения | Время команд | Ручные действия | Статус | Доказательство |
|---|---|---|---|---|---|---|
| Чистое подключение Hermes | Профиль сохранён, MCP-запись в `config.yaml`, доступ проверяется | `camp connect hermes --server …` → RC 0; записаны `.hermes/config.yaml`, skill, `SOUL.md`; `camp doctor --profile … --write` → `reachable+authorized`, `write/read check passed`; `hermes mcp test agent-camp` → `Connected (2619ms)`, 3 tools | connect 89 мс; doctor 302 мс; mcp test 4330 мс | 1 команда connect; 1 проверка; предусловие — инициализированный `SOUL.md` | PASS (адаптер+MCP); живая сессия NOT TESTED | `evidence/hermes-connect.log`, `hermes-doctor.log`, `hermes-mcp-test.log` |
| Hermes: map → пространство → read → write → новая сессия → нахождение и использование | Записанное знание видно и читается в новой сессии, используется в новой записи | `map` → только `workspace`; `start`; `camp.write('/knowledge/baseline-note.md', … ZEBRA-42 …)`; новый процесс `camp bridge` → `map(space=workspace)` находит заметку; `read` возвращает маркер; `write('/knowledge/baseline-use.md', …)` использует его | map 14–19 мс; start 10–14 мс; write 43 мс; read 30–31 мс; use 29–40 мс | 1 сессия записи; 1 новая сессия чтения; 1 команда использования | PASS на уровне MCP-моста | `evidence/checks.jsonl` → `hermes_cross_session` |
| Перезапуск сервера (Hermes) | Доступ и документ сохраняются | Остановлен и снова запущен `camp-server serve`; `doctor --write` → `reachable+authorized`; `read` возвращает тот же `revision` `b89d8343-f99f-4a4c-a395-ed6e51db2605` | doctor 302 мс; read 35 мс | 1 перезапуск (действие оператора, не пользователя) | PASS | `evidence/checks.jsonl` → `restart_persistence` |
| Чистое подключение Codex | Профиль сохранён, MCP-запись в `config.toml`, Codex видит сервер | `camp connect codex --server …` → RC 0; записаны `.codex/config.toml`, `.codex/AGENTS.md`, skill; `codex mcp list` → `agent-camp … enabled`; `camp doctor --write` → `write/read check passed`; `camp bridge` → `map` 14 мс | connect 69 мс; `codex mcp list` ~1170 мс; doctor 302 мс | 1 команда connect; 1 новый сеанс Codex (не проверен) | PASS (адаптер+MCP); живая сессия NOT TESTED | `evidence/codex-connect.log`, `codex-doctor.log`, `codex-map.json` |
| Codex: первый сценарий через мост | Тот же путь записи/чтения/новой сессии работает | `camp bridge --profile 127-0-0-1-18090` → `tools/list` = `map`, `run`, `start`; `map` → `workspace`; doctor write/read passed | map 14 мс; doctor 302 мс | 1 новый сеанс (не проверен живым Codex) | PASS на уровне MCP-моста | `evidence/codex-map.json`, `checks.jsonl` |
| Подключение по приглашению (закрытая регистрация) | Новое устройство подключается по одноразовому коду | `camp invite create --public-url …` → `Code:` длиной 101 символ; `camp connect hermes --server … --invite-stdin` → RC 0; `doctor --write` → passed | connect 60 мс; doctor 302 мс | оператор создаёт приглашение; код переносится вручную; пользователь подаёт его на stdin | PASS (функция); UX-препятствие подтверждено | `evidence/invite.txt` (код не публикуется), `invite-connect.log` |
| Обновление v0.4.2 → v0.4.3 на тех же данных | Документ и доступ устройства сохраняются | v0.4.2 `setup`/`serve`; подключение клиентом v0.4.3; записан `/knowledge/upgrade-note.md` (`UPGRADE-77`, revision `473cb51c-90f0-434a-a2d8-743deb4e9fc8`); сервер остановлен; v0.4.3 `serve` на тех же данных; `doctor --write` → authorized; `read` → тот же revision | doctor 329 мс; read 54 мс | 1 замена бинарника (оператор) | PASS для данных и credential; `camp update`/миграции NOT TESTED | `evidence/checks.jsonl` → `upgrade_persistence`; `server-v042.log`, `server-v043-on-v042-data.log` |
| Отказ в доступе к запрещённому пространству | Пространство не видно; `map`/`start` возвращают отказ | Создано `secret-space` с `access.visibility=closed`; discovery показывает только `workspace`; `map(space=secret-space)` → `access denied`; `start(primary_space=secret-space)` → `access denied` | map 5–14 мс; start 6 мс | 1 действие оператора по созданию пространства | PASS | `evidence/checks.jsonl` → `access_denial` |
| Живая сессия Hermes | Агент сам вызывает map/read/write | Не запускалась: нет авторизации модели в изолированном профиле; проверен только `hermes mcp test` | — | — | NOT TESTED | `evidence/hermes-mcp-test.log` |
| Живая сессия Codex | Агент сам вызывает map/read/write | Не запускалась: `codex login status` = `Not logged in`; реальный `auth.json` не копировался | — | — | NOT TESTED | `evidence/codex-map.json` |

## 4. Подтверждённые препятствия (до 5)

### P1. `camp connect` сообщал “connected” при `pending-reload` и не давал команды проверки — исправлено

- Воспроизведение: чистый `HOME`; `camp connect hermes --server http://127.0.0.1:18090` (или `camp setup --server … --clients codex,hermes --non-interactive`). Вывод: `Reload the client… Generated files do not verify a live connection. Bootstrap: user-rule. State: pending-reload…` и затем `Camp profile "…" connected to …`.
- Влияние: пользователь видит слово “connected” и может остановиться, не перезапустив клиент и не проверив доступ; цель 10 минут не подтверждена, а сообщение противоречит само себе.
- Минимальное исправление: использовать уже выполненную в `connection.Connect` проверку `/v1/identity` (новый сетевой вызов не добавлять) и печатать итог: `server access verified` либо причину отказа; добавить точную следующую команду `camp doctor --profile <name> --write` и «start a new session in each configured client». Не называть профиль “connected” без указания, что проверен доступ, а интеграция ещё ждёт перезагрузки.
- Критерий приёмки: в выводе `connect` есть отдельное состояние проверки и точная команда `camp doctor --profile … --write`; regression-тест на успех; при ошибке `connection.Connect` успешный вывод не печатается.

### P2. Приглашение на закрытый сервер — код длиной 101 символ и ручной перенос

- Воспроизведение: `registration.mode=disabled`; `camp invite create --public-url …`; `Code:` содержит 101 символ; на другом устройстве код нужно вручную перенести и подать через `--invite-stdin`.
- Влияние: без разработчика/оператора новый пользователь не понимает, где взять код и как его ввести; это прямое препятствие для 10-минутного сценария на закрытом сервере.
- Минимальное исправление: продуктовое решение (короткий код, ссылка/страница авторизации) не выбрано; в этой итерации менять механизм аутентификации нельзя. Ограничиться документированием точного пути и, при отдельном решении, добавить короткий человекочитаемый код без смены одноразовости/срока/прав.
- Критерий приёмки: после отдельного продуктового решения пользователь получает приглашение и подключается без переноса длинного секрета; до этого — зафиксированное ограничение.

### P3. Hermes требует предварительно инициализированный профиль

- Воспроизведение: чистый `HERMES_HOME` без `SOUL.md`; `camp connect hermes --server …` → `initialize this Hermes profile with hermes setup first: SOUL.md is missing or empty`.
- Влияние: дополнительный ручной шаг и возможный тупик, если Hermes не установлен; в лаборатории потребовалось вручную создать `SOUL.md`.
- Минимальное исправление: усилить сообщение точной командой (`hermes setup`) и явно сказать, что после неё нужно повторить `camp connect`; не добавлять новую логику установки Hermes.
- Критерий приёмки: в сообщении есть точная команда и следующий шаг; тест на текст ошибки.

### P4. Для Codex нет команды проверки живого MCP-соединения — текст исправлен в P1, отдельной команды нет

- Воспроизведение: `codex mcp list` показывает `agent-camp` и `enabled`, но не проверяет запуск моста; `codex` не имеет аналога `hermes mcp test`.
- Влияние: пользователь может считать настройку готовой по наличию строки в `codex mcp list`, хотя живое соединение не проверено.
- Минимальное исправление: не добавлять новую команду; в выводе `connect` для Codex явно писать «start a new Codex session» (а не «reload the client») и давать `camp doctor --write` как проверку доступа. Полную клиентскую проверку оставить на отдельное решение.
- Критерий приёмки: вывод не предлагает несуществующий “reload” для Codex; содержит «start a new Codex session» и команду doctor.

## 5. Приоритетный следующий шаг

1. P1 исправлен: вывод разделяет проверенный доступ, `pending reload` и точную команду `camp doctor --write`; regression-тест добавлен.
2. P2 — продуктовое решение (короткий код/ссылка); код аутентификации не менять до отдельного решения.
3. P3 — низкоприоритетная правка текста ошибки Hermes; текущее сообщение уже содержит `hermes setup`.
4. Следующая проверка — живая сессия Hermes/Codex и чистое устройство macOS; в этой песочнице они не проверены.

## 6. Исправление P1: до и после

Изменение (только вывод существующего пути, без новой функциональности):

- `camp-cli/connect_device.go`: после успешной установки интеграций `camp connect` печатает `Camp profile "…" connected to …; server access verified.` (доступ уже проверен внутри `connection.Connect`), затем отдельной строкой `Client integration is pending reload: start a new session in each configured client to load Camp.` и точную команду `Verify write access and the loaded tools: camp doctor --profile "…" --write`.
- `camp-cli/clients/bootstrap.go`: для Codex текст стал `Start a new Codex session…`, для Hermes — `Start a new Hermes session…`; для остальных клиентов прежний `Reload the client…`.
- `camp-cli/connect_test.go`: добавлен `TestConnectReportsVerifiedAccessAndNextSteps` — проверяет, что вывод содержит `server access verified`, `pending reload`, `Start a new Codex session` и команду `camp doctor --profile … --write`.

До (`evidence/hermes-connect.log`):

```text
Bootstrap: user-rule. State: pending-reload — verify tools after the client reloads and connects.
Camp profile "127-0-0-1-18090" connected to http://127.0.0.1:18090.
```

После (`evidence/fix-hermes-connect.log`, `fix-codex-connect.log`):

```text
Start a new Hermes session to load Camp and its startup instructions; no project directory is required. Generated files do not verify a live connection.
Bootstrap: user-rule. State: pending-reload — verify tools after the client reloads and connects.
Camp profile "127-0-0-1-18090" connected to http://127.0.0.1:18090; server access verified.
Client integration is pending reload: start a new session in each configured client to load Camp.
Verify write access and the loaded tools: camp doctor --profile "127-0-0-1-18090" --write
```

Проверка после изменения:

- `go build ./...`, `go vet ./...`, `go test -count=1 ./...` — все пакеты `ok` (тесты runner без `CAMP_TEST_PYTHON` пропущены штатно; живой runner проверен ниже);
- `go test -race -count=1 ./camp-cli/...` — `ok`;
- повторный чистый `connect hermes` — 56 мс, `connect codex` — 44 мс, RC 0;
- `camp doctor --profile … --write` — `reachable+authorized`, `write/read check passed`;
- повторный первый сценарий: `map` 17 мс, `start` 11 мс, `write` 46 мс, `read` 41 мс, новая сессия `read` 36 мс, маркер `FIX-99` найден (`evidence/fix-first-scenario.log`).

Оставшиеся блокеры после исправления: P2 (приглашение), P3 (предусловие Hermes), живые сессии Hermes/Codex, чистое macOS-устройство, npm/npx, production и штатный `camp update`.

## 7. Ограничения измерений

- Время в таблице — время выполнения команд в лаборатории (секунды/миллисекунды), не время пользователя и не время исследования.
- Живые сессии Hermes/Codex, чистое macOS-устройство, npm/npx, Herdr, production и `camp update` не проверены.
- Обновление проверено заменой бинарника сервера на тех же данных, а не штатным `camp update` с миграциями.
- Приглашение проверено на тестовом коде; сам код не публикуется.
- Раннер: `camp_runner.py` взят из рабочей копии, а Python 3.12/Monty — из установленного runtime v0.4.2; отдельный runtime v0.4.3 не собирался (`uv sync --offline` не нашёл wheel `pydantic-monty-runtime` в кэше). Это ограничивает вывод о полной совместимости релизного runtime, но не влияет на проверенные сценарии доступа/данных.

## 8. Второй проход: детерминированный end-to-end без LLM (2026-12-28)

Метод: отдельный тестовый сервер на `127.0.0.1:18092`, два изолированных устройства A и B, реальные `camp bridge`/MCP и реальный Monty-раннер. LLM-сессия не использовалась; это сознательное ограничение, а не симуляция живого агента. Время ниже — время команд, не время пользователя.

| Сценарий | До | После | Статус |
|---|---|---|---|
| Две сессии пишут один документ; вторая получает конфликт | `{"error":"commit not accepted","status":"conflict"}` — без указания, что делать | `{"error":"conflict: another change was accepted first; call camp.refresh() and re-apply with a new operation id","status":"conflict"}`; после `camp.refresh()` и нового `operation_id` запись проходит | PASS |
| Тот же `operation_id` с изменённым кодом после ошибки | `{"error":"conditional write conflict","status":"failed"}` — без причины | `conditional write conflict: operation_id already used with different code; use a new operation_id` | PASS |
| Неверный аргумент внутри `run` (`start_line=0`) | `{"error":"execution failed","status":"failed"}` | `{"error":"invalid request","status":"failed"}` | PASS |
| Отказ доступа внутри `run` (чтение закрытого пространства) | `{"error":"execution failed","status":"failed"}` — неотличимо от ошибки кода | `{"error":"access denied","status":"failed"}` | PASS |
| Python-исключение (`1/0`) | `execution failed` | остаётся `execution failed` — намеренно, чтобы не протекать значения пользовательского кода | PASS (ограничение задокументировано) |
| Устаревшая pinned-сессия после чужой записи | чтение возвращает старую ревизию и старый `snapshot`; после `camp.refresh()` — новую | поведение соответствует контракту; отдельного флага stale нет | PASS |
| Перезапуск сервера и resume сессии | сессия сохраняется в control-БД; чтение работает; старый map cursor отклоняется `invalid map cursor; restart map without cursor`; новый map работает | — | PASS |
| Продолжение map cursor на 30 документах | 3 страницы, 30 уникальных записей, `coverage=complete`, `scan_complete=true`, `output_complete=true` | — | PASS |

### Что исправлено во втором проходе

1. **Ошибки колбэков SDK больше не теряются в `execution failed`.** `runner/camp_runner.py` помечает только доверенные ошибки колбэка одноразовым префиксом; `runner/runner.go` превращает их в `camp.SDKError`; `Sessions.Run` возвращает понятное сообщение (`access denied`, `invalid request`, `conflict`). Произвольные Python-исключения по-прежнему скрыты.
2. **Конфликт стал восстановимым.** Receipt конфликта явно требует `camp.refresh()` и новый `operation_id`; повтор того же `operation_id` с другим кодом объясняет, что нужен новый идентификатор.
3. **Контракт bootstrap приведён к реальному SDK.** В пользовательскую инструкцию добавлены: передача возвращённого cursor теми же аргументами, продолжение truncated read через `next_line`/`next_offset` с `next_separator`, восстановление после конфликта через `camp.refresh()` и новый `operation_id`. Plugin-копия `SKILL.md` синхронизирована, добавлен тест на присутствие этих указаний.

### Проверки второго прохода

- `go build ./...`, `go vet ./...`, `go test -count=1 ./...` с `CAMP_TEST_PYTHON` — все пакеты `ok`.
- Race: `camp-cli/...`, `camp-server/runner`, `camp-server/api` и отдельный тест `TestRunReportsSDKErrorAndConflictRecovery` в `camp-server/camp` — `ok`. Полный `go test -race ./...` в этой песочнице не завершён (процесс обрывается на пакете `camp`), поэтому не выдаю его за пройденный.
- Детерминированные прогоны: `deep-conflict-final.json`, `deep-errors-final.json`, `deep-stale.json`, `deep-cursor-restart.json`, `deep-pages.json` в `/root/.hermes/cache/scratch/camp-polish-lab/evidence/`.
- CLI-проверка `camp workspace review comment --herdr-draft` с текстом 2800 символов: после изменения классификации снова возвращает `error_code=review_rejected` (до этого surfaced `invalid request` ломал release smoke).

### Осталось за пределами подтверждённого

- Живые LLM-сессии Hermes/Codex, чистое macOS-устройство, npm/npx, Herdr, production и штатный `camp update` не проверены.
- Приглашение (101-символьный код) остаётся продуктовым решением.
- Устаревшее чтение в pinned-сессии не помечается отдельным флагом; агент видит `snapshot`, но должен сам решить, когда делать `refresh`. Это соответствует документированной модели сессий, а не дефект этого прохода.

## 9. Третий проход (2026-12-28): P2-регрессии PR #18, подтверждённые независимым проверяющим

Коммиты `3d66b46` и `3eef9b4`. Источник — независимый review (диагностические артефакты `camp-review-*` в scratch). Каждый случай сначала закреплён regression-тестом на реальном Monty (`CAMP_TEST_PYTHON`), затем минимально исправлен; прежний green CI не считался доказательством отсутствия дефектов.

### 9.1 Подделка доверенной ошибки SDK из пользовательского кода — PASS (исправлено)

- Воспроизведение: внутри `run` выполнить `try: camp.read('/missing', space='not-allowed') except RuntimeError as err: marker = str(err)` и затем `raise RuntimeError(marker + ' SYNTHETIC_PRIVATE_VALUE')`.
- До: доверенность определялась случайным строковым префиксом в `str(err)`, который пользовательский код видел; receipt становился `access denied SYNTHETIC_PRIVATE_VALUE`.
- После: `runner/camp_runner.py` больше не содержит nonce и не решает доверенность. Go-координатор (`camp-server/runner/runner.go`, `exchange`) запоминает ошибку callback, шлёт в Python только класс из `camp.SafeCallbackError` (явный allowlist: `access denied`, `invalid request`, `conflict`, `not found`; иначе `Camp SDK call failed`) и при кадре `"error"` от Python возвращает `SDKError` только по записанной ошибке. `context.Canceled`/`DeadlineExceeded` пробрасываются; прочие Python-исключения остаются `execution failed`.
- Тест: `TestRealMontyForgedCallbackErrorDoesNotLeak` (`camp-server/runner/runner_test.go`): класс остаётся `access denied`, синтетическое значение не попадает в ошибку.

### 9.2 Утечка внутренних ошибок хранилища через callback — PASS (исправлено)

- Воспроизведение: injected callback error `open /synthetic/private/storage/HEAD: permission denied` доходила наружу как `camp_sdk: open /synthetic/private/storage/HEAD: permission denied` и была видна пользовательскому Python-коду.
- После: в Python уходит только `camp.SafeCallbackError(err)`; наружу — только безопасный класс. Полезные semantics сохранены: `conflict`/`invalid request`/`access denied`/`not found` различимы, восстановление после конфликта (`camp.refresh()` + новый `operation_id`) работает; атомарность, ACL и replay-инварианты не менялись.
- Тесты: `TestRealMontyCallbackErrorHidesInternalDetail`, `TestRealMontyInternalCallbackDetailHiddenFromUserCode`, `TestRealMontyCallbackErrorClassStaysVisible`.

### 9.3 Терминальный отказ review оставался `unconfirmed` — PASS (исправлено)

- Воспроизведение: receipt `{status: failed, error: access denied}` (также `not found`, `object not found`) давал `reviewRefused == false`; Herdr `draft.pending` не снимался, редактирование блокировалось, replay старой operation сохранял отказ.
- После (`installer/workspace/review.go`): `timeout` больше не считается отказом — действие могло выполниться; `failed` с `execution failed`/`invalid request`/`access denied`/`not found`/`object not found` — окончательный отказ; прочие `failed` — неизвестный исход, `pending` сохраняется.
- Тест: `TestReviewRefusalRequiresDefinitiveReceipt` — 11 случаев (`pending`, `timeout`, неизвестный `failed` → не отказ; `conflict` и явные отказы → отказ).

### Проверки третьего прохода (перезапущены на финальном HEAD четвёртого прохода)

- `go build ./...`, `go vet ./...` — PASS.
- `go test -count=1 ./...` с `CAMP_TEST_PYTHON` (реальный Monty) — все пакеты `ok`.
- `go test -race -count=1 ./camp-server/runner ./camp-server/camp ./camp-server/api ./camp-cli/...` — `ok` (полный `go test -race ./...` целиком не заявляется).
- `docker build -t agent-camp .` — PASS (обязателен, так как менялся runner).
- Исходные exploit-сценарии независимого проверяющего выполняются через указанные regression-тесты, а не через self-check.

## 10. Четвёртый проход (2026-12-28): backlog расширения клиентов — GitHub Copilot (VS Code) и Windsurf/Cascade

Разрешение: пользователь расширил scope на согласованный backlog `agent-camp:/backlog/harness-coverage`; партия — tier-1: Copilot в VS Code и Windsurf. Live-чтение backlog через Camp MCP оказалось недоступно: `map()` отвечает, но `run()` с любым `camp.*` возвращает `execution failed` (сессия `18396e61-7cd1-433f-a3ce-94ede1632afa`); содержимое карточек не прочитано, ретраи не выполнялись, записей в Camp нет. Состав партии взят из явного указания пользователя. ZCode/Z.ai, Cline/Kiro/Kilo и GLM-совместимость в этот проход не начинались.

Официальные источники (открыты 2026-12-28): `code.visualstudio.com/docs/copilot/customization/mcp-servers` (user `mcp-config.json` под `$COPILOT_HOME`, workspace-root `.mcp.json`, stdio `type`/`command`/`args`), `code.visualstudio.com/docs/copilot/customization/custom-instructions` (`.github/copilot-instructions.md` или `AGENTS.md`; «не создавать конкурирующую копию»), `docs.windsurf.com/windsurf/cascade/memories` (`~/.codeium/windsurf/memories/global_rules.md`, 6000 символов; `.windsurf/rules/*.md`, 12000/файл).

### Что добавлено — только существующий контракт адаптеров (`Install`/`Preview`, managed MCP entry, managed block, `.camp-backup`, dry-run)

- `camp connect copilot`: user — `$COPILOT_HOME/mcp-config.json` (по умолчанию `~/.copilot`), `copilot-instructions.md`, `skills/using-agent-camp`; `--project` — `.mcp.json`, `.github/copilot-instructions.md` (или блок в существующий непустой `AGENTS.md`), `.github/skills/using-agent-camp`. Запись `type: stdio`; launcher с `${` отклоняется до записи.
- `camp connect windsurf`: user — `~/.codeium/windsurf/mcp_config.json` (форма официального примера, без `type`), managed block в `memories/global_rules.md` без ссылки на неустановленный skill; лимит 6000 символов проверяется до записи; `--project` отклоняется (документирован только user-level MCP); `$` в launcher или имени профиля отклоняется.
- Уровень: **configuration-tested / experimental**. Слово «поддерживается» не используется.

### Сценарии и статусы

| Сценарий | Ожидаемый результат | Наблюдение / доказательство | Статус |
|---|---|---|---|
| Copilot user: существующий конфиг, повторный connect | чужие `mcpServers` и settings сохранены, нет дублей, skill и инструкции установлены один раз | `TestCopilotUserInstallMergesExistingConfigAndRepeats` | PASS (config) |
| Copilot `COPILOT_HOME` absolute / relative | absolute переносит конфиг, инструкции и skill; relative — отказ до записи | `TestCopilotCustomHomeSelectsProfile` | PASS |
| Copilot `--project` | `.mcp.json`, `.github/skills/...`, существующий `copilot-instructions.md` сохранён с одним блоком | `TestCopilotProjectInstallUsesWorkspaceFiles` | PASS |
| Copilot `--project` с непустым `AGENTS.md` | блок в `AGENTS.md`, конкурирующего файла нет | `TestCopilotProjectReusesExistingAgentsFile` | PASS |
| Copilot malformed JSON (user и project) | отказ, файл не изменён, нет backup и частичной установки | `TestCopilotMalformedConfigLeftUntouched` | PASS |
| Copilot launcher с `${` | отказ до записи | `TestCopilotRefusesInterpolatedLauncher` | PASS |
| Windsurf user: конфиг + правила, повтор | чужие entries сохранены, нет `type`, один блок, нет skill, лимит соблюдён | `TestWindsurfUserInstallMergesRulesAndRepeats` | PASS |
| Windsurf `--project` | отказ до записи | `TestWindsurfProjectScopeRefusedBeforeWrites` | PASS |
| Windsurf `$` в launcher / имени профиля | отказ до записи | `TestWindsurfRefusesDollarInLauncherAndProfile` | PASS |
| Windsurf 6000 / 6001 символов | ровно 6000 принято, 6001 отказ без записи | `TestWindsurfGlobalRulesLimit` | PASS |
| Preview `--print` (оба) | только Camp-owned содержимое, без чужих secrets, без записей | `TestTier1PreviewHidesExistingSettingsAndWritesNothing`; CLI в lab: `camp-tier1 connect copilot windsurf --profile work --print` → `evidence/tier1-preview.json` (`access: unverified`, 3 и 2 файла), файлов не записано | PASS |
| CLI: ключи в `connect`, `windsurf --project` | usage содержит `copilot\|windsurf`; `--project` exit 1 с явной причиной | выполнено в lab на свежесобранном бинарнике | PASS |
| Живой Copilot в VS Code: agent находит Camp → read/write → новая сессия использует знание → denied space недоступен | tool call в новом чате, отказ по закрытому пространству | нет VS Code и Copilot access в песочнице | NOT TESTED |
| Живой Windsurf/Cascade: тот же сценарий | tool call в новой сессии Cascade | нет Windsurf и модельной авторизации | NOT TESTED |
| Copilot CLI / JetBrains / cloud agents | — | вне scope; user-файл может читать Copilot CLI, но не проверено | NOT TESTED |
| Windsurf team allowlist / approvals | — | не проверялось; auto-approve/trust не включается | NOT TESTED |
| Сборка сайта Docusaurus | — | нет `website/node_modules`; новых страниц нет, `docs.include`/sidebar не менялись | NOT TESTED |

Ручной check-list для машины с IDE — в `docs/evaluations/camp-bootstrap.md` (раздел «Tier-1 adapters»).

### Проверки четвёртого прохода

`go build ./...`, `go vet ./...`, `go test -count=1 ./...` с `CAMP_TEST_PYTHON`, `go test -race -count=1 ./camp-cli/...` — PASS на финальном HEAD после последней правки. Docker build для этого изменения не требуется (runner не менялся).

## 11. Итог и следующий шаг

- Пользователь получил: (1) закрытие трёх подтверждённых P2-регрессий — подделка и утечка ошибок SDK, терминальный отказ review; (2) два tier-1 адаптера `copilot` и `windsurf` уровня configuration-tested с честной маркировкой и ручным check-list.
- Не проверено: живые IDE-сессии Copilot/Windsurf, Copilot CLI/JetBrains/cloud-агенты, Windsurf team allowlists, сборка сайта, production; порог 10 минут для новых клиентов не измерялся. Время выполнения команд в lab не является временем пользователя.
- Следующий шаг: независимая проверка Hermes (самопроверка не является review); затем на машине с VS Code и Windsurf выполнить ручной check-list и записать фактические версии; следующая партия backlog — только по отдельному разрешению.
