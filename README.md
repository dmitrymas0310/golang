# Financial Planner: Gateway → gRPC Ledger → PostgreSQL

Проект содержит два независимых Go-модуля. Gateway обслуживает HTTP и вызывает Ledger по gRPC. Ledger выполняет валидацию, проверяет бюджеты, сохраняет расходы и конкурентно рассчитывает отчёты. Домен, сервис и PostgreSQL-репозитории остаются в Ledger; Gateway не импортирует его Go-модуль, SQL-драйвер или Redis.

## Быстрый запуск

Нужны Docker с Compose, Make и Goose. Для разработки бинарей и генерации также нужен Go 1.27 и `protoc`. Goose можно установить командой:

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.29.0
```

Из корня репозитория:

```bash
cp .env.example .env       # заполнить значения
make migrate-up           # запускает db, ждёт healthy и применяет миграции
make compose-up           # db + ledger + gateway; миграции проверяются повторно
curl http://localhost:8080/ping
curl http://localhost:8080/ready
curl http://localhost:8080/api/transactions
```

После создания `.env` весь стенд можно поднять **одной командой `make compose-up`**: она сначала выполняет `migrate-up`, затем собирает и запускает приложения с ожиданием готовности. Автоматических миграций внутри приложений нет. При первом запуске БД создаётся из `POSTGRES_DB`; последующие запуски сохраняют данные в именованном томе.

```bash
docker compose ps
make logs                 # поток логов gateway, ledger и db; Ctrl+C завершает просмотр
make compose-down         # останавливает стенд, сохраняет том и данные
```

`db` использует `postgres:18` с healthcheck `pg_isready`; его том подключён к `/var/lib/postgresql`. Ledger ждёт здоровую БД, Gateway — БД и запуск Ledger. Gateway при старте проверяет стандартный gRPC Health API Ledger, который также проверяет чтение бюджетов из БД. Healthcheck Gateway обращается к `/ready`. gRPC-порт Ledger не публикуется на хост.

Оба Dockerfile используют multi-stage build (`golang:1.27-alpine` → `alpine:3.24`), `CGO_ENABLED=0`, `-ldflags="-s -w"` и пользователя `app`. Контекст Gateway — только `financial-planner/gateway`; контекст Ledger — `financial-planner`.

## Makefile

| Цель | Действие |
| --- | --- |
| `make build` | Собрать `bin/ledger` и `bin/gateway` |
| `make test` | Выполнить `go test ./...` отдельно в двух модулях |
| `make migrate-up` | Поднять `db`, дождаться healthy и выполнить Goose up с `DATABASE_URL` |
| `make migrate-down` | Откатить одну SQL-миграцию Goose; соответствующая таблица и данные удаляются |
| `make compose-up` | Миграции, сборка и запуск трёх сервисов с ожиданием готовности |
| `make compose-down` | Остановить Compose с сохранением тома |
| `make logs` | Следить за логами трёх сервисов |
| `make proto` | Сгенерировать локальные protobuf/gRPC-пакеты в обоих модулях |

Make загружает `ENV_FILE` (по умолчанию `.env`) и экспортирует значения в дочерние процессы. Используйте совместимый формат `KEY=VALUE`, как в `.env.example`. Аргументы командной строки Make имеют приоритет, например:

```bash
make HTTP_PORT=8088 compose-up
make test TEST_FLAGS='-race -shuffle=on -count=1' TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
make ENV_FILE=/path/to/stand.env compose-up
```

Если `.env` отсутствует, используются переменные окружения и значения по умолчанию приложений/Compose. Пути инструментов можно переопределить: `GO=...`, `GOOSE=...`, `PROTOC=...`. `make test` без `TEST_DATABASE_URL` пропускает SQL-интеграционные тесты; остальные тесты выполняются. Тесты SQL создают отдельные схемы и удаляют их после проверки.

## Переменные окружения

`.env` не коммитится. Compose читает его для интерполяции, Make — для запуска инструментов. Бинарные приложения читают окружение процесса и сами `.env` не загружают.

| Переменная | По умолчанию в примере | Назначение |
| --- | --- | --- |
| `COMPOSE_PROJECT_NAME` | `financial-planner` | Имена сети, контейнеров и тома |
| `POSTGRES_IMAGE` | `postgres:18` | Образ PostgreSQL |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `postgres`, `postgres`, `cashapp` | Инициализация БД |
| `DB_BIND_ADDR`, `DB_PORT` | `127.0.0.1`, `5432` | Публикация порта БД для Goose с хоста |
| `DATABASE_URL` | `postgres://…@localhost:5432/cashapp?sslmode=disable` | Goose и нативный Ledger на хосте |
| `LEDGER_DATABASE_URL` | `postgres://…@db:5432/cashapp?sslmode=disable` | DSN контейнера Ledger |
| `GRPC_PORT` | `50051` | Порт Ledger внутри контейнера или нативного процесса |
| `LEDGER_ADDR` | `localhost:50051` | Адрес для нативного Gateway |
| `LEDGER_COMPOSE_ADDR` | `ledger:50051` | Передаётся контейнеру Gateway как `LEDGER_ADDR` |
| `HTTP_BIND_ADDR`, `HTTP_PORT` | `0.0.0.0`, `8080` | Публикация HTTP и порт Gateway |
| `REQUEST_TIMEOUT` | `2s` | Таймаут каждого HTTP-запроса, передаваемый в gRPC и SQL |
| `STARTUP_TIMEOUT` | `5s` | Проверка БД в Ledger / подключения gRPC в Gateway |
| `SHUTDOWN_TIMEOUT` | `5s` | Ожидание завершения активных запросов |
| `READINESS_TIMEOUT` | `500ms` | Таймаут проверки Ledger из `/ready` |
| `READ_HEADER_TIMEOUT`, `IDLE_TIMEOUT` | `5s`, `60s` | Настройки HTTP-сервера |
| `STOP_GRACE_PERIOD` | `10s` | Время Compose до принудительной остановки контейнера |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | `localhost:6379`, `0`, пусто | Необязательный кеш Ledger |
| `TEST_DATABASE_URL` | пусто | Включение SQL-интеграционных тестов |

Пример DSN и адресов в `.env.example` вычисляется из имени пользователя, пароля, имени БД и портов. На хосте используется `localhost`; внутри сети Compose — имена `db` и `ledger`. Gateway получает только адрес Ledger и свои HTTP-настройки, без DSN БД. Порты и таймауты проверяются при старте; неверное значение останавливает процесс с ошибкой.

В Compose Redis не запускается. Ledger пишет сообщение о недоступном необязательном кеше и рассчитывает отчёты через PostgreSQL. При доступном Redis результаты сводки кешируются на 30 секунд.

## HTTP API и примеры

| Метод | Путь | Результат |
| --- | --- | --- |
| GET | `/ping` | `200`, `{"message":"pong"}` — жив HTTP-процесс |
| GET | `/ready` | `200`, `{"status":"ready"}` — Ledger и БД готовы; иначе `503` |
| POST / GET | `/api/budgets` | Создать/обновить бюджет (`201`) / получить список (`200`) |
| POST / GET | `/api/transactions` | Добавить расход (`201`) / получить список (`200`) |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | `200`, суммы по категориям |
| POST | `/api/transactions/bulk?workers=4` | `200`, сводка импорта |
| PUT | `/api/budgets` | Прежняя заглушка `501` |

Примеры для новой БД:

```bash
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' -d '{"category":"еда","limit":1000}'
curl -i http://localhost:8080/api/budgets
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2026-11-02"}'
curl -i http://localhost:8080/api/transactions
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[{"amount":50,"category":"еда","date":"2026-11-03"},{"amount":0,"category":"еда","date":"2026-11-03"}]'
```

Отчёт возвращает `{"еда":450}` до bulk; обе даты включены, пустой отчёт — `{}`. Bulk принимает массив того же формата, что одиночный POST, и вызывает пул воркеров **в Ledger** через RPC `ImportTransactions`. По умолчанию используются 4 воркера, допустимы 1–32. Пример ответа:

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}
```

Индексы с нуля, ошибки отсортированы по индексу. `errors` всегда массив, в том числе `[]`. Завершённый импорт возвращает `200`, даже если все элементы отклонены. Повреждённый JSON/неверные типы и неверный `workers` дают `400` до RPC. Валидация сущностей, правило бюджета и SQL находятся в Ledger.

## Ошибки, таймауты и завершение

| gRPC-статус | HTTP | JSON |
| --- | --- | --- |
| `InvalidArgument` | `400` | Сообщение в `error` |
| `FailedPrecondition`, `Aborted` | `409` | `{"error":"budget exceeded"}` |
| `DeadlineExceeded` | `504` | `{"error":"request timed out"}` |
| `Canceled` | `504` | `{"error":"request canceled"}` — сохранён контракт ДЗ 9 |
| Остальные, включая `Unavailable`/`Internal` | `500` | `{"error":"internal server error"}` |

Ответы имеют `Content-Type: application/json; charset=utf-8`; внутренние подробности остаются в логах. Неизвестный путь возвращает `404`, неподдерживаемый метод — `405`.

Middleware создаёт `context.WithTimeout` с `REQUEST_TIMEOUT`, передаёт `r.Context()` в каждый RPC, а Ledger передаёт его в сервис и Context-варианты SQL. При истечении времени возвращается 504, поздний результат отбрасывается. При отмене bulk уже сохранённые записи остаются в БД; Ledger получает частичную сводку и логирует её перед возвратом gRPC-ошибки. HTTP-ответ 504 содержит только `error`.

`SIGINT`/`SIGTERM` запускают корректное завершение: Gateway перестаёт принимать HTTP, ждёт активные запросы и закрывает gRPC-соединение; Ledger выполняет `GracefulStop`, затем при необходимости `Stop` и освобождает PostgreSQL/Redis. После `SHUTDOWN_TIMEOUT` незавершённые операции принудительно отменяются. Compose оставляет дополнительное время `STOP_GRACE_PERIOD`.

## Protobuf и локальный запуск бинарей

Контракт — [proto/ledger/v1/ledger.proto](proto/ledger/v1/ledger.proto). Для генерации установите [protoc](https://protobuf.dev/installation/) со стандартными `.proto` и плагины:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
make build
```

Make генерирует `ledger.pb.go` и `ledger_grpc.pb.go` в обоих модулях, используя `paths=source_relative` и локальные import mappings. Пакеты — `ledger/ledger/v1` и `gateway/ledger/v1`; третьего Go-модуля нет. Схема содержит пять основных RPC и `ImportTransactions`; readiness использует стандартный gRPC Health API. Не редактируйте сгенерированные файлы вручную.

Для нативного запуска сначала `make migrate-up`; остановите контейнеры приложений, если их порты заняты. Затем в двух терминалах из корня:

```bash
set -a; . ./.env; set +a
./bin/ledger
```

```bash
set -a; . ./.env; set +a
./bin/gateway
```

## Запуск на виртуальной машине

Установите Docker Compose, Make и Goose, скопируйте репозиторий и создайте `.env`. Укажите длинный URL-безопасный пароль PostgreSQL и нужный `HTTP_BIND_ADDR`/`HTTP_PORT`. Выполните `make compose-up`, проверьте `/ping`, `/ready`, `docker compose ps` и `make logs`. gRPC остаётся внутри Compose, порт БД по умолчанию привязан к loopback. `make compose-down` сохраняет именованный том; удаление тома удаляет данные.

## Структура и проверки

- `proto/ledger/v1/` — общий контракт;
- `financial-planner/ledger/internal/domain`, `service`, `repository/pg` — бизнес-логика и SQL;
- `financial-planner/ledger/internal/transport/grpc` — серверный адаптер и readiness;
- `financial-planner/gateway/internal/api` — HTTP DTO/обработчики, маппинг статусов;
- `financial-planner/gateway/internal/ledgerclient` — соединение с Ledger;
- `financial-planner/*/ledger/v1` — локальные сгенерированные пакеты.

`make test` проверяет сообщения, статусы, DTO, middleware, readiness и отмену реального RPC через `bufconn`. При заданном `TEST_DATABASE_URL` выполняются SQL-тесты Ledger в изолированных схемах. Сквозная проверка Compose проверяет HTTP → gRPC → PostgreSQL, bulk, ошибки, готовность и восстановление после остановки Ledger.

Проверка ДЗ 12 выполнена на отдельном Compose-стенде: оба модуля прошли `-race`, включая SQL-тесты, и 30 HTTP-проверок прошли успешно. Проверены все шесть бизнес-операций, ошибки 400/409/500, `/ready` при остановке Ledger и БД, восстановление соединения и сохранение данных после `compose-down/up`. При блокировке таблицы расходов и `REQUEST_TIMEOUT=50ms` получен 504, SQL-ожидание прекратилось, heartbeat и работники завершились по `ctx.Done()`; после проверки возвращены 2s. Проверены все цели Make, включая генерацию protobuf и откат/повторное применение миграции на тестовой БД.
