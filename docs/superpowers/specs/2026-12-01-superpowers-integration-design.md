# Camp × Superpowers: workspace в жизненном цикле разработки

Дата: 2026-12-01. Статус: проект спецификации, реализация не утверждена.
Требование пользователя: интеграция в исходные инструкции и механизмы процесса,
без необходимости отдельно вызывать маленький skill совместимости.

## Идея

После однократного включения Camp участвует в обычной цепочке Superpowers:
startup → brainstorming → design → plan → execution → review → handoff.
В новой сессии агент видит актуальные основания и точку продолжения; завершённые
этапы сохраняют проверяемые результаты, даже если локальный scratch workspace удалён.

Пример: Claude Code готовит согласованный дизайн и план; Codex продолжает
разрешённую работу на том же коммите. Контекст и результаты берутся из Camp,
файлы и код сверяются с Git. Пользователь не пересказывает историю и не вызывает
«сохрани в Camp» после каждого этапа.

## Проверенные механизмы upstream

Source review 2026-12-01, commit `22f0b463e7a5e579904dd6211a520321035526f7`,
manifest version 7.0.2. Установленный в текущей сессии marketplace plugin — 7.0.1;
он использован для brainstorming, но не считается той же compatibility baseline.
[Исходники](https://github.com/obra/superpowers/tree/22f0b463e7a5e579904dd6211a520321035526f7).

| Место | Подтверждённое поведение | Изменение для Camp |
|---|---|---|
| `hooks/hooks.json`, `hooks/session-start` | SessionStart startup/clear/compact; инъекция using-superpowers | Добавить bounded workspace bootstrap при включённом provider |
| `skills/using-superpowers/SKILL.md` | Первичные инструкции по выбору навыков | Обязательное чтение настроенного workspace до зависимых действий |
| `skills/brainstorming`, `skills/writing-plans` | Дизайн, согласование, файлы и план | Версионные refs и checkpoints этапов |
| `skills/executing-plans/scripts/task-start`, `task-done` | Начало задачи; тесты и completion line в ledger | Структурированные события и доставка в Camp |
| `skills/subagent-driven-development/scripts/task-brief`, `review-package` | Передача заданий/пакетов для ревью | Входные Camp refs и результат проверки версии |
| `.codex-plugin/plugin.json` | Skills объявлены, `hooks` пуст | Опора на изменённые native instructions; не обещать Claude hook в Codex |

Имеются конкретные hooks и scripts, но общего workspace provider API или готовой
шины lifecycle-событий не обнаружено. Ниже проектируется такое расширение.
Runtime совместной работы ещё не проверен.

## Подходы

| Подход | Выбор |
|---|---|
| Опциональный workspace provider в исходных skills + структурированные события helpers | Рекомендуется: покрывает загрузку контекста и сохранение результата |
| Только внешний SessionStart hook | Не обеспечивает completion, согласования и SDD; недостаточно |
| Перенести весь execution runtime в Camp | Лишает upstream штатного ledger и усложняет выполнение; не требуется |

Предпочтительно предложить upstream расширение с локальным default и Camp adapter.
Без принятия upstream полноценная поставка требует явного решения о поддерживаемой
сборке на pinned revision. Автоматический patch plugin cache не допускается.
Проектный AGENTS.md может задавать настройку, но не заменяет native изменения.

## Состав первой версии

1. Workspace config, provider contract и Camp adapter на существующих MCP/HTTP
   интерфейсах Camp. Серверный формат хранения и sandbox не меняются.
2. Интеграция в using-superpowers и поддерживаемые startup/compaction пути.
3. Изменения native brainstorming/writing-plans: refs, согласование точной версии,
   checkpoint при завершении этапа.
4. События исполнения в inline и SDD, включая результаты whole-branch review.
5. Надёжная локальная очередь доставки событий и явное состояние pending/failed.
6. Восстановление контекста и проверка repo/plan перед продолжением.
7. Проверки совместимости с pinned upstream и как минимум Claude Code/Codex.

Настройка opt-in: проект задаёт provider, логическую идентичность сервера, space,
root document ID и mapping. Локальный profile/credentials остаются приватными.
При выключенном provider прежние инструкции и helpers ведут себя как раньше.

## Данные и владение

| Сведения | Оригинал / роль Camp |
|---|---|
| Код, design, plan | Git; Camp хранит refs и неизменяемые снимки design/plan для чтения |
| Task ledger и runtime workspace | Superpowers; Camp хранит checkpoints и структурированные результаты |
| Решения, общий контекст, handoff | Camp |
| Тесты | Реальный запуск; Camp хранит команду, exit code, время и состояние кода |
| Согласование | Решение пользователя о конкретном содержимом и scope |

Снимок design/plan в Camp — archival artifact с hash и repo/path/commit, не второй
редактируемый оригинал. Для правки нужен файл Git и новая версия. Незакоммиченный
файл получает hash и dirty=true; его snapshot не доказывает доступность кода на
другой машине. Generated local exports проверяются по hash, не затирают пользовательские файлы.

Общий `task_key` передаётся явно между интеграциями. Эта интеграция пишет только
в `/integrations/tasks/<task-key>/superpowers/`, например brief, artifacts и events.
Matt Pocock/Herder имеют свои подветки, статусы и связанные refs. `task_key` не
выводится из названия задачи. У координатора есть `execution_id`, у каждой
подзадачи свой `subtask_id`; одинаковый номер шага другого плана не совпадает.

Event envelope: schema_version, event_id, task_key, execution_id, subtask_id
при наличии, integration, event_type, timestamp, actor, input refs с revision,
plan/design content hashes, repo identity, commit/dirty и payload. Согласование
указывает кем и какая версия была утверждена; это не право на merge/release.

## События и обязанности

Предлагаемые семантические события: execution.started, design.recorded, design.approved, plan.recorded,
plan.approved, task.started, task.verified, review.recorded, handoff.recorded.
Это новые события интеграции; их названия не выдаются за существующий API.

- Native design/plan skills формируют содержательные события в своих обычных
  точках записи. Approval формируется только из явного согласования пользователя.
- `task-start/task-done` дают факты выполнения. Нулевой exit code тестов даёт
  task.verified, но не доказывает выполнение всех требований и не завершает весь план.
- SDD coordinator формирует задания с bounded input refs; исполнители пишут
  отдельные результаты. Только координатор обновляет общий brief и итог плана.
  При inline execution координатором является текущая сессия.
- Перед очисткой scratch workspace итог и нужные evidence должны быть приняты
  Camp либо надёжно сохранены в очереди вне удаляемого scratch. Pending виден
  пользователю; удаление единственной недоставленной копии запрещено.

## Алгоритм загрузки и восстановления

1. Startup path читает только локальную config и добавляет короткое указание на
   workspace. Сеть не должна блокировать запуск harness. Инструкция содержит
   идентичность, а не все тексты и не секреты.
2. Изменённый using-superpowers обнаруживает/проверяет пространство и читает
   guidance отдельным read-only run с продолжениями. Затем через map/outline/read
   выбирает задачу и необходимые документы. Скрытого relevance ranking нет.
3. При compaction/новом исполнителе передаются task_key, pinned refs, текущий
   execution и незавершённый шаг. Если harness не предоставляет hook, тот же
   контракт выполняет native skill перед следующим этапом; поддержка явно указана
   в матрице, не заявляется одинаковой для всех клиентов.
4. Перед началом зависимого этапа сверяются текущие plan/design refs, применимость
   approval и код. Content-only изменение прочитанного документа может не вызвать
   конфликт Camp, поэтому успешная запись не является проверкой свежести плана.
5. Агент продолжает обычный upstream процесс. Результаты поступают через native
   checkpoints/helpers, без отдельной пользовательской команды сохранения.

## Доставка, ошибки и повтор

Runtime helper создаёт event_id один раз и записывает immutable envelope в
локальную outbox вне scratch и Git. Формат и путь определит implementation plan.
Доставщик — предлагаемый host-side адаптер, а не код в sandbox Camp с доступом
к filesystem. Он обращается к существующему Camp API через приватный профиль.

Доставка at-least-once. Детерминированный путь event_id + payload hash обеспечивает
сверку после потери Camp-сессии: тот же payload — уже принят, другой — ошибка.
Повтор того же run в живой сессии использует исходный operation ID. Cursor/receipts
и очередь — локальное control state, не документы общей памяти. После readback
с принятой записью событие помечается delivered.

Git commit, ledger и Camp не имеют общей транзакции. Локальный успех с ошибкой
доставки показывается как «выполнено локально, синхронизация pending»; повтор
не запускает тест/commit заново. Изменения одного checkpoint внутри Camp можно
записать атомарно в одном пространстве. Pending не означает approved/completed.

Недоступность Camp не запрещает независимую уже разрешённую работу. Если без
непрочитанного решения нельзя выбрать следующий шаг, этап блокируется. Denied
останавливает доставку в этот space; очередь не переадресуется. Отзыв авторизации
выключает retries до явного восстановления. Конфликт brief решает координатор
на новом снимке, не last-write-wins. Не хранить полные логи, транскрипты и секреты.

## Критерии приёмки

1. Обычный запуск Superpowers с включённым provider читает Camp без отдельного
   skill; startup и восстановление после compaction проверены для каждого harness.
2. Native brainstorming/writing-plans фиксируют согласованные версии; правка
   содержания не наследует старый approval.
3. Inline task-done сохраняет реальную проверку; failed test не создаёт успешное
   task.verified. SDD даёт тот же контракт через отдельные результаты исполнителей.
4. События переживают сетевой сбой, потерю Camp-сессии и перезапуск доставщика
   без дубликатов и повторного запуска действий. Несовпавший hash — явная ошибка.
5. Очистка scratch не теряет pending evidence; повторная доставка заканчивается
   readback. Ложного сообщения «всё сохранено» нет.
6. Новая сессия восстанавливает правильный plan и видит историчность старых тестов;
   отсутствие нужного кода/dirty-файлов блокирует зависимое продолжение.
7. Два исполнителя не перезаписывают общий brief. Изменённые refs обнаруживаются
   отдельно от серверного CAS-конфликта.
8. Provider off не требует Camp, не меняет семантику upstream helpers и согласований.
9. Поставка включает исходные изменения skills/helpers и автоматическую доставку;
   только startup-напоминание не проходит приёмку.

## Границы и решения перед планом

Не переносим worktrees, не строим scheduler, не разрешаем автоматически merge,
release или рассылки. Не вводим новые runtime dependencies без отдельного
согласования. Точные config schema, helper signatures и host-side module placement
задаются планом с сохранением границ camp-cli/installer и camp-server.
До реализации требуется утвердить scope и путь поставки upstream-расширения.

## Уточнение для плана от 2026-12-02

[План реализации](../plans/2026-12-02-superpowers-integration.md) задаёт общий
клиентский CLI/outbox для Superpowers и мода Herdr (`herdrdev/herdr-app`).
Опциональный launch_id в execution.started позволяет панели подтвердить начало
запуска по результату агента. Это не события другого продукта herder.sh.
Планирование разрешено пользователем; исполнение пока не начато.
