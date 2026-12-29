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

### 9.4 Обработанная ошибка SDK ошибочно классифицировала позднейшую ошибку программы — PASS (исправлено)

- Воспроизведение (независимый review): внутри `run` код ловит ошибку `camp.read(...)` (`access denied`) и продолжает работу; позднее независимое исключение (`1/0`, `RuntimeError('user')`) получало класс старой callback-ошибки, потому что `exchange` помнил `callbackErr` до конца запуска.
- Probe на реальном Monty: класс хоста через границу песочницы не сохраняется (`exception()` возвращает `builtins.RuntimeError` с теми же args), песочница не может объявлять классы с наследованием.
- После: Python-хост шлёт маркер `camp_sdk` только если непойманное исключение — `RuntimeError`, чьи args совпадают с **записью самого хоста** о последней ошибке callback (запись сбрасывается при каждом новом вызове SDK и в конце запуска); Go использует класс только из своей записи (`callbackErr`), иначе `execution failed`. Подделанный текст (`access denied SYNTHETIC_PRIVATE_VALUE`) теперь остаётся generic, а не получает ложную причину.
- Тесты: `TestRealMontyHandledCallbackErrorThenProgramErrorIsGeneric` (4 случая + re-raise пойманной SDK-ошибки), обновлённый `TestRealMontyForgedCallbackErrorDoesNotLeak`; RED на прежней логике подтверждён (`evidence/runner-prefix.log`), GREEN после исправления (`evidence/runner-postfix.log`).

### 9.5 Коллизия имени сервера и чужой SKILL.md перезаписывались — PASS (исправлено)

- Воспроизведение: существующий `mcpServers["agent-camp"]` с другим `command`/`args`, лишними `env`/`tools` или другим транспортом молча заменялся; таблица `[mcp_servers.agent-camp]` в Codex (включая подтаблицу `.env`) заменялась целиком; чужой `SKILL.md` по пути Camp заменялся на копию Camp.
- После: Camp заменяет только запись своей формы (stdio, строковый `command`, `args = ["bridge","--profile",…]`; для Codex — ключи ⊆ command/args/env_vars, `env_vars` ровно как у Camp); старый путь launcher обновляется, всё прочее — отказ до записи без backup и частичной установки. Codex: подтаблица или изменённые `env_vars` — отказ. `SKILL.md` заменяется только если он текущий или более ранний навык Camp (frontmatter `name: using-agent-camp`), иначе отказ.
- Тесты: `TestForeignServerEntryIsLeftUntouched`, `TestForeignSkillFileIsLeftUntouched`, `TestForeignCodexTableIsLeftUntouched`; существующие сценарии обновления (`TestArgumentsAfterClientKeepValues`, `TestCodexWhitespaceTableReinstall`, `TestCodexReinstallPreservesNestedTables`) остаются зелёными.
- Не покрыто в этом проходе: JSON-Patch путь native-клиентов (Gemini/OpenCode/Hermes YAML) — существующее поведение замены `mcpServers[name]` не менялось; отмечено как следующий пункт.

### Проверки третьего прохода (перезапущены на финальном HEAD)

- `go build ./...`, `go vet ./...` — PASS.
- `go test -count=1 ./...` с `CAMP_TEST_PYTHON` (реальный Monty) — все пакеты `ok`.
- `go test -race -count=1 ./camp-server/runner ./camp-server/camp ./camp-server/api ./camp-cli/...` — `ok` (полный `go test -race ./...` целиком не заявляется).
- `docker build -t agent-camp .` — PASS (обязателен, так как менялся runner).
- Исходные exploit-сценарии независимого проверяющего выполняются через указанные regression-тесты, а не через self-check.

## 10. Адаптеры Copilot и Windsurf вынесены в отдельные PR (2026-12-28)

По правилу «один harness = один PR» адаптеры GitHub Copilot (VS Code) и Windsurf editor (stable) удалены из итогового diff PR #18 обычным коммитом (история сохранена: исходные коммиты `9134d1f`, `ec17d09`, `a2cd150` остаются в ветке) и перенесены в независимые ветки от актуального `origin/main` (`6ee528a`):

| Клиент | Ветка | PR | Уровень проверки |
|---|---|---|---|
| GitHub Copilot в VS Code | `codex/harness-copilot` | #19 | configuration-tested; live NOT TESTED |
| Windsurf editor (stable) | `codex/harness-windsurf` | #20 | configuration-tested; live NOT TESTED; вариант Cascade (JetBrains) plugin/Cortex (`~/.config/devin/mcp_config.json`, лимит правил 12000) и Next build не покрываются |

Общие безопасные primitives (гарды присвоения, раздел 9.5) остаются в #18 и применяются ко всем адаптерам после его слияния.

## 11. Итог и следующий шаг

- Пользователь получил: (1) закрытие подтверждённых P2-регрессий (9.1–9.3); (2) исправление ложной классификации после обработанной ошибки SDK (9.4); (3) гарды присвоения: чужие записи MCP/таблицы Codex/SKILL.md не перезаписываются (9.5); (4) разделение PR: общие исправления в #18, Copilot — #19, Windsurf — #20.
- Не проверено: живые IDE-сессии (см. #19/#20), native JSON-Patch путь для коллизий, сборка сайта, production; порог 10 минут не измерялся. Время команд не является временем пользователя.
- Следующий шаг: независимая проверка Hermes (#18, #19, #20); затем следующие клиенты backlog — по одному PR на клиента.

## 12. Четвёртый проход (2026-12-28): общий слой H00 для PR #18 — reconnect, принадлежность записи, disabled

Источник: согласованная спецификация H00 (`h00-design-r4.md`) и план
`h00-plan-18-r2.md` с уточнениями Дениса/Hermes. Работа выполнена в изолированном
экспорте `codex/product-polish` @ `0443593` внутри лаборатории; общая `.git`,
ветка `codex/harness-kilo` и её незакоммиченные файлы не изменялись.

### 12.1 Дефект: повторный `connect` не мог заменить свою же запись — исправлено

До: для Gemini CLI и OpenCode v1/v2 повторное подключение (сменился профиль или
перенесён launcher) падало с `changed during installation; rerun`, повтор падал так
же; файл оставался со старой записью. Причина: hujson переписывал буфер «before»
на месте, и `applyInstall` не узнавал файл. После: `nativeJSON` парсит копию.
 RED наблюдён (`task1-red.log`), GREEN — `TestNativeMergeLeavesCallerBufferUntouched`,
`TestNativeReconnectReplacesExistingEntry` (gemini/opencode/opencode-v2/hermes).

### 12.2 Принадлежность записи: доказательство команды, а не только форма argv — исправлено

До: guard #18 принимал любую `command` с bridge-подобными аргументами; Codex
`command` не проверялся вовсе; native-путь и Hermes YAML заменяли безусловно.
После: запись заменяется только при доказательстве P1 (текущий launcher), P2
(launcher сохранённого профиля — только метаданные `profiles.Store`, без чтения
credential) или P3 (regular-файл с теми же байтами, открытие non-blocking,
проверка типа дескриптора, лимит 64 Миб, без выполнения). Чужая команда,
нерегистрированный старый путь, symlink/каталог, лишние ключи → отказ до записи.
Codex-сообщения и прежние guards сохранены. Тест `TestOwnershipMatrix`: 7 путей
(Claude Code, Cursor, Codex, Gemini, OpenCode v1, OpenCode v2, Hermes) × 10
случаев — 70 подтестов PASS; YAML проверяется через struct (`command` и `args`).

### 12.3 Disabled: сохраняется документированный флаг — исправлено

OpenCode v1 `enabled: false` (upstream тег v1), OpenCode v2 `disabled: true`,
Codex `enabled = false` — сохраняются и сообщаются с подсказкой; surplus/
malformed (`disabled: false`, `enabled = true`, `enabled = "false"`, чужая
версия флага) → foreign, файл не тронут. Для Claude Code/Cursor/Gemini/Hermes
флаг не документирован в прочитанных источниках — ничего не сохраняется,
ключ считается чужим. 16 подтестов PASS — 3 сохранения + 13 surplus (`task3-disabled.log`).

### 12.4 Проверки (exit codes без маскировки)

`go build ./...` 0 · `go vet ./...` 0 · `CAMP_TEST_PYTHON=<real Monty> go test -count=1 ./...`
0 (21 ok) · `go test -race -count=1 ./camp-cli/...` 0 · `git diff --check` 0.
Полный прогон выполнен вне sandbox (httptest-сокеты), данные — только scratch/temp.

### 12.5 Совместимость с клиентскими PR (10.2, без merge)

Патч применяется чисто к `0443593` во всех snapshot. Copilot (#19): delta
применяется текстуально, но тесты не компилируются рядом с этим изменением —
дубли `assertNoWrites`/`writeFile`/`campEntry` в `copilot_test.go`. Windsurf
(#20), Freehand (#21), ZCode (#22), Cline (#23), Kiro (#24): текстовый конфликт в
`camp-cli/clients/bootstrap.go`. Каждый клиентский PR — **BLOCKED on #18** до
внедрения общего предиката и удаления дубликатов; конфликты записаны как файлы и
hunks, здесь не разрешались.

### 12.6 Независимое ревью и проход исправлений

Свежий ревьюер (отдельный контекст, только чтение) проверил весь diff против
спецификации 7.1–7.4 и Review Focus: все пять пунктов Review Focus — OK; путей
записи до отказа нет; cross-vet windows/darwin — 0. Находки:

- **Important:** при npm-дистрибуции (`~/.camp/bin/<version>/camp`) обновление
  меняет и путь, и байты launcher; после `connect` профиль сохраняет новый
  launcher, старый путь больше не зарегистрирован → собственная запись Camp
  отклоняется, и отказ «липкий» до ручного удаления. Исправлено частично: отказ
  для Camp-подобной записи с недоказанной командой теперь называет её
  «Camp's earlier entry» с путём команды и говорит, что делать (6 подтестов,
  `TestUnprovenCampShapedEntryNamesTheCommand`). Полный фикс — хранить прежние
  launcher в профиле (`PreviousLaunchers`, изменение схемы в
  `installer/connection`) — вне файлов этого плана; требует отдельного решения.
- **Minor (исправлено попутно в том же коде):** таблица Codex без `command`
  или без `args` заменялась; теперь — общий отказ (R9c).
- **Minor (отложено):** недоступный каталог profiles (EACCES) прерывает любую
  установку — fail closed, редко; дубликат-ключи JSON в generic-пути (прежнее
  поведение); `//go:build !windows` вместо `unix` (не целевые платформы).
- Docs: счётчики выправлены; отказ для plugin-записи (`type: http`) теперь
  покрыт тестом (`plugin http entry`).

### 12.7 Второе независимое ревью Hermes (RED-тесты) — исправлено

Hermes проверил патч на чистом `0443593`, прогнал `go test ./camp-cli/clients`
(PASS) и нашёл два дефекта с RED-тестами:

1. **Доказательство по пути (P1/P2) принимало существующий каталог/иной
   non-regular как launcher.** Исправлено: путь доказывает только regular-файл
   или отсутствующий путь (старый launcher, которого уже нет, по-прежнему
   доказывает записанный путь — как в тестах); каталог, symlink, устройство и
   неразрешимый путь → отказ без записи. Заодно P3 приведён к §7.2 и
   обязательному уточнению: SHA-256 только ограниченных regular открытых
   дескрипторов, `os.SameFile` против проверенного файла, ничего не исполняется,
   разные пути равных байтов допустимы. Тесты `TestPathProofRefusesNonRegularAndUnresolved`,
   `TestContentProofIsBoundedAndRegular`, `TestContentProofFailsClosedOnSwappedFile`.
2. **Подсказка OpenCode v1/v2 советовала flip boolean, который следующий
   reconnect отвергает как foreign.** Исправлено: подсказка — только удалить
   ключ (не запись); добавлены тесты полного восстановления (пользователь
   удаляет ключ → reconnect включает сервер, флаг не возвращается) и
   сохранения сторонних серверов/настроек на обоих шагах
   (`TestEnableHintRecommendsOnlyRemoval`, `TestDisabledRecoveryAfterRemovingTheKey`).

Moved+upgraded с неизвестным старым путём — проверенный безопасный отказ по
§7.2: ничего не пишется, схема профиля не расширяется, live/P-h не обещается.

### 12.8 Третье независимое ревью (R8/R9/R13) — инварианты закрыты

Регрессионные тесты написаны до исправлений (RED), затем GREEN:

1. **Один интерпретируемый путь (P1/P2):** оба пути канонизируются перед
   сравнением (существующие компоненты резолвятся, финальный — нет, stat идёт по
   канонической форме); `.`/`..` отклоняются для всех доказательств
   (`link/../camp` через symlink-каталог больше не «same launcher»); политика
   отсутствующего зарегистрированного launcher сохранена.
2. **Codex TOML:** значения парсятся (basic/literal strings, escape),
   inline-комментарий вне строк учитывается, `#` внутри строки — часть значения;
   `enabled = false # …` сохраняется вместе с комментарием; пустая одноимённая
   таблица на EOF / только комментарий / незакрытая строка → отказ без записи.
3. **Generic JSON:** дублированные ключи в любом месте файла → отказ до
   защитной проверки (ambiguous JSON).
4. **Hermes YAML:** учитываются теги — нестроковые скаляры, кастомные теги
   маппинга, нестроковые ключи → foreign.

### 12.9 Четвёртое независимое ревью — завершающие инварианты

1. **Завершающий разделитель / пустые компоненты пути** не канонизируются в
   launcher (Unix `/`, на Windows оба разделителя); политика отсутствующего
   зарегистрированного launcher сохранена.
2. **Codex TOML строго:** пустой `command` — не владение; дубликат ключа в
   таблице и текст после `]` заголовка → отказ; комментарий заголовка
   сохраняется при перезаписи; незакрытая строка в любой строке файла → отказ
   до записи. Позитивная fixture — валидный TOML. Ограничение: TOML-парсера в
   `go.mod` нет и не добавляли — вся остальная невалидность файла вне
   многострочных/незакрытых строк Camp не определяет.
3. **Hermes:** негативные тесты используют доказанно зарегистрированный
   синтетический launcher — отказ только по типу/тегу/ключу (контрольная
   строковая fixture принимается).

### 12.10 Пятое независимое ревью — шлюз чужого TOML и соседние таблицы

1. **Некорректный TOML в чужой части (`model =` без значения) переписывался.**
   Исправлено: каждая строка вне таблицы Camp должна быть *подтверждённым*
   однострочным TOML (`toml_lines.go`: пустые/комментарии, заголовки,
   `key = value` со строкой/числом/булевым/датой/массивом/inline-table,
   закрывающимися на той же строке); иначе — отказ до записи. Мультистрочные
   значения (валидный TOML) тоже отказываются — fail-closed без новой
   зависимости. **Нужно решение Hermes:** принять fail-closed для
   мультистрочных значений или разрешить строгий TOML-парсер как
   validation-only зависимость.
2. **Валидный соседний `[mcp_servers.other]` после таблицы Camp считался её
   дополнительными настройками.** Исправлено: «extra settings» только для
   реальных дочерних таблиц `mcp_servers.agent-camp.*`; сосед сохраняется
   побайтно (literal-строки, комментарии, inline env, quoted dotted keys).
3. Прежние fixtures `[model = "x"]` (невалидный TOML) заменены на валидный
   `model = "x"` — тесты больше не проходят случайно.

### 12.11 Не проверено

Любое live-поведение клиентов; transport; строки матрицы H00 8.5 остаются
NOT TESTED. Это детерминированные configuration tests.
