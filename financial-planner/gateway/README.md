# Gateway

Контейнерный запуск описан в [корневом README](../../README.md#docker-compose-gateway-и-postgresql-дз-11): PostgreSQL → миграции Goose с хоста → Gateway → проверка healthcheck и API. `gateway/Dockerfile` собирает библиотеку Ledger вместе с Gateway; контекст сборки — весь `financial-planner`. Compose использует DSN с хостом `db`, порт Gateway — `8080`.

Gateway обслуживает прежние HTTP-эндпойнты транзакций и бюджетов. Он получает готовый `ledger.Service` через фабрику `ledger.Open(ctx)`: данные хранятся в общей PostgreSQL, а результаты отчётов — в Redis с TTL **30 секунд**. CLI Ledger проверяет подключение и показывает данные; отдельный HTTP-процесс Ledger не требуется.

При запуске фабрика Ledger читает окружение, открывает PostgreSQL и проверяет его через `PingContext`, создаёт репозитории и сервис, подключает Redis. Миграции выполняются отдельно. Фабрика возвращает `(service, closeFn, err)`; Gateway передаёт сервис в конструктор `api.NewHandler` и регистрирует маршруты методом `RegisterRoutes` и вызывает `defer closeFn()` внутри `run`. При ошибке запуска `main` логирует ошибку и завершает процесс с ненулевым кодом. При ошибке HTTP-сервера ресурсы закрываются до завершения процесса.

Gateway не импортирует `database/sql`, `pgx` и пакеты репозиториев и не использует `ledger.DB`. Все обработчики, включая отчёт, вызывают переданный интерфейс с контекстом HTTP-запроса.

Нужны Go 1.27.0 и Docker. Команды подготовки выполняются из каталога `financial-planner`.

## Создание БД и запуск Redis

```bash
docker run --name cashcraft-postgres \
  -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=cashapp \
  -d postgres:18

docker run --name cashcraft-redis \
  -p 127.0.0.1:6379:6379 \
  -d redis:7-alpine

docker exec cashcraft-postgres pg_isready -U postgres -d cashapp
docker exec cashcraft-redis redis-cli PING
```

Продолжайте после ответа PostgreSQL `accepting connections` и Redis `PONG`; при начальной инициализации повторите проверки готовности.

БД `cashapp` создаётся из `POSTGRES_DB` при первом запуске нового контейнера. Для уже существующих контейнеров используйте `docker start cashcraft-postgres cashcraft-redis` вместо повторного создания.

## Окружение, миграции и старт

В каждом терминале сервисов задайте одинаковые параметры:

```bash
export DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
export REDIS_ADDR='localhost:6379'
export REDIS_DB='0'
export REDIS_PASSWORD=''
```

Пустой `REDIS_PASSWORD` означает подключение без пароля; для Redis с авторизацией укажите его значение. `DATABASE_URL` имеет приоритет над отдельными `DB_*`. `.env` автоматически не загружается.

Из `financial-planner` установите Goose и примените схему:

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.29.0
export PATH="$(go env GOPATH)/bin:$PATH"
goose -dir ledger/migrations postgres "$DATABASE_URL" up
goose -dir ledger/migrations postgres "$DATABASE_URL" status
```

Откат последней миграции (удаляет соответствующую таблицу вместе с данными):

```bash
goose -dir ledger/migrations postgres "$DATABASE_URL" down
```

Сначала проверьте Ledger из `financial-planner`:

```bash
cd ledger
go run ./cmd/ledger
```

Успешный старт логирует подключения к PostgreSQL и Redis, выводит данные и завершает CLI. Затем в новом терминале с теми же переменными из `financial-planner` запустите Gateway:

```bash
cd gateway
go run .
```

Сервер слушает `:8080`. Ответы имеют `Content-Type: application/json; charset=utf-8`, ошибки — формат `{"error":"…"}`. При недоступном Redis отчёты читаются из PostgreSQL.

## Эндпойнты

| Метод | Путь | Результат |
| --- | --- | --- |
| GET | `/ping` | `200`, проверка сервера |
| POST | `/api/budgets` | `201`, создание или обновление бюджета категории |
| GET | `/api/budgets` | `200`, бюджеты по категории |
| POST | `/api/transactions` | `201`, расход со сгенерированным ID |
| POST | `/api/transactions/bulk?workers=4` | `200`, сводка пакетного импорта |
| GET | `/api/transactions` | `200`, расходы по дате и ID по убыванию |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | `200`, суммы по категориям, JSON-кеш 30 секунд |
| PUT | `/api/budgets` | `501`, заглушка |

Ошибки валидации и диапазона дат возвращают `400`, превышение бюджета — `409` с `{"error":"budget exceeded"}`, внутренние ошибки — `500`.

### Пакетный импорт транзакций

`POST /api/transactions/bulk` принимает JSON-массив объектов с теми же полями, что одиночный `POST /api/transactions`. Gateway передаёт весь массив и контекст запроса в `ledger.Service.ImportTransactions`; Ledger обрабатывает элементы конкурентно через обычный `AddTransaction`, сохраняя валидацию и проверку бюджета.

По умолчанию используются **4 воркера** (`ledger.DefaultImportWorkers`). Параметр `?workers=N` принимает целое число от **1 до 32** (`ledger.MaxImportWorkers`); фактическое число воркеров ограничено также числом элементов. Некорректный параметр, включая пустой или повторённый `workers`, возвращает `400` до импорта.

Пример для новой БД без бюджета категории «еда»:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[
    {"amount":450,"category":"еда","description":"ланч","date":"2026-11-02"},
    {"amount":0,"category":"еда","date":"2026-11-02"}
  ]'
```

Ответ `200 OK`:

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}
```

`accepted` — число сохранённых записей, `rejected` — число отклонённых. `index` отсчитывается от нуля в исходном массиве; ошибки сортируются по индексу. Без ошибок поле `errors` равно `[]`. Пустой массив возвращает `{"accepted":0,"rejected":0,"errors":[]}`. Ошибки отдельных элементов, включая превышение бюджета, входят в сводку с HTTP-кодом `200`; детали внутренних ошибок хранения заменяются на `internal server error`.

Без `workers` применяется значение 4. Например, импорт пустого массива:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk' \
  -H 'Content-Type: application/json' \
  -d '[]'
```

Ответ `200`: `{"accepted":0,"rejected":0,"errors":[]}`. Для проверки неверного числа воркеров:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=0' \
  -H 'Content-Type: application/json' \
  -d '[]'
```

Ответ `400`: `{"error":"workers must be an integer between 1 and 32"}`.

Структура HTTP-сводки — `BulkImportResponse`, элемент ошибки — `BulkImportErrorResponse` в `internal/api/import.go`. Gateway формирует её из `ledger.BulkImportResult`, переводя доменные причины в сообщения для клиента:

| Поле | Тип JSON | Значение |
| --- | --- | --- |
| `accepted` | число | Количество подтверждённых сохранений |
| `rejected` | число | Количество элементов с ошибкой |
| `errors` | массив | Все ошибки отклонённых элементов; без ошибок — `[]` |
| `errors[].index` | число | Позиция элемента в исходном массиве, начиная с нуля |
| `errors[].error` | строка | Сообщение об ошибке элемента |

Для завершённого импорта `accepted + rejected` равно числу входных элементов, длина `errors` равна `rejected`. **Код 200 сохраняется и при отклонении всех элементов.** При прерывании всего импорта ответ — `504` и `{"error":"request timed out"}` либо `{"error":"request canceled"}`; сводка не подменяет JSON-ошибку. Все ответы имеют `Content-Type: application/json; charset=utf-8`.

Повреждённый JSON, объект вместо массива, `null`, элементы `null`, неверные типы полей или лишние данные после массива возвращают `400` без обработки элементов. Семантические ошибки транзакций (например, отрицательная сумма или невозможная дата) учитываются поэлементно в `rejected`.

На импорт действует общий таймаут **2 секунды**; отмена и истечение дедлайна возвращают прежний `504` с `{"error":"request canceled"}` или `{"error":"request timed out"}`. Воркеры и отправитель заданий завершаются по контексту, переданному до SQL-операций. Ledger возвращает Gateway частичную сводку вместе с ошибкой контекста: число подтверждённых сохранений и начатых операций с ошибкой, включая отменённые. Неначатые элементы в сводку не входят. Gateway записывает `transaction import interrupted: accepted=N rejected=M: <причина>` после завершения импорта; HTTP-тело `504` сохраняет формат с одним полем `error`, даже если middleware уже отправил ответ до получения итоговой сводки. У каждой записи своя SQL-транзакция: уже сохранённые записи остаются в БД при отмене запроса. При конкурентной обработке порядок сохранения не гарантирован, поэтому при ограниченном бюджете выбор принятых элементов может различаться.

### Сводка по категориям

`GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` возвращает объект с суммами по категориям. Пример запроса:

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
```

Пример ответа при наличии расходов на еду и транспорт за ноябрь:

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8

{"еда":1234.56,"транспорт":789}
```

Параметры обязательны. Gateway разбирает обе даты как календарные даты в UTC, проверяет `from <= to` и передаёт включённый интервал в `ledger.Service.GetReportSummary` вместе с `r.Context()`. Один день (`from == to`) допустим. Отсутствующие параметры, неправильный формат и невозможные календарные даты возвращают `400` с описанием ошибки, без вызова Ledger. Пустая сводка возвращается как `{}`.

Истечение дедлайна возвращает `504` и `{"error":"request timed out"}`, отмена — `504` и `{"error":"request canceled"}`. Это применяется и к обёрнутым ошибкам контекста, возвращённым сервисом. Внутренний результат Ledger и Redis-кеш остаются списком `category`/`total`; HTTP DTO преобразует его в объект.

## Таймауты запросов

`TimeoutMiddleware` устанавливает для каждого запроса дочерний контекст через `context.WithTimeout` с лимитом **2 секунды** (`DefaultRequestTimeout`). Он подключён в `RegisterRoutes` ко всем маршрутам Gateway, включая `/api/*` и `/ping`. Обработчики передают `r.Context()` в сервис Ledger; более ранний дедлайн или отмена родительского контекста сохраняются.

Лимит настраивается константой в [internal/api/timeout_middleware.go](internal/api/timeout_middleware.go):

```go
const DefaultRequestTimeout = 2 * time.Second
```

Для изменения значения отредактируйте константу, пересоберите и перезапустите Gateway (`go run .` из каталога `financial-planner/gateway`). HTTP-таймаут применяется к каждому запросу отдельно; стартовый таймаут фабрики Ledger 5 секунд и TTL кеша 30 секунд задаются независимо.

При истечении времени возвращается **504 Gateway Timeout** с `Content-Type: application/json; charset=utf-8` и телом `{"error":"request timed out"}`. При отмене родительского контекста используется тот же код **504** и тело `{"error":"request canceled"}`, если соединение ещё позволяет отправить ответ. После обычного завершения запроса дочерний контекст также отменяется через `defer cancel()`.

Ответ обработчика буферизуется: при таймауте его частичные данные и заголовки отбрасываются, а поздняя запись возвращает `http.ErrHandlerTimeout`. Паники передаются внешнему `JSONMiddleware` и сохраняют прежний ответ `500`. Отмена работы кооперативная: сервис и операции хранения должны учитывать `ctx.Done()` и `ctx.Err()`; middleware не может принудительно остановить горутину, игнорирующую контекст.

### Проверка обычного и короткого таймаута (ДЗ 9, пункт 6)

Проверено на запущенном Gateway с PostgreSQL 18 и Redis 7 в отдельном временном окружении. CLI Ledger также успешно запущен. Запрос:

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
```

| Условия | Результат |
| --- | --- |
| Обычный таймаут 2 с, промах кеша | `200`, `{"еда":1234.56,"транспорт":789}`, около 7 мс |
| Повторный запрос с готовым кешем | `200`, те же суммы, менее 1 мс |
| Таймаут 2 с, искусственно медленный SQL | `200` за 1,32 с; heartbeat каждые 400 мс |
| Временный таймаут 50 мс, тот же медленный SQL | Все 10 запросов: `504`, `{"error":"request timed out"}`, 51–52 мс |
| Возвращён таймаут 2 с, тот же медленный SQL | Снова `200` за 1,32 с |

Для воспроизводимой задержки только в одноразовой БД сумма читалась через SQL-функцию с `pg_sleep(0.65)` на строку; получение категорий оставалось быстрым, поэтому отмена происходила при работающих горутинах суммирования. Перед каждым запросом удалялся только соответствующий ключ кеша. В код приложения задержки не добавлялись; после проверки тестовая SQL-функция и представление удалены.

Каждый таймаут сопровождался записями:

```text
report heartbeat stopped: context deadline exceeded
report calculation canceled via ctx.Done(): context deadline exceeded; workers finished
```

После каждого ответа проверено отсутствие активных запросов Gateway в `pg_stat_activity`; отменённый отчёт не попадал в Redis. После серии запросов в дампе всех горутин тестового процесса отсутствовали обработчики таймаута, расчёт отчёта, его работники и heartbeat; новых heartbeat после отмены не было. Дамп получен через `SIGQUIT` принадлежащего проверке процесса, без добавления диагностических HTTP-ручек. Исходный `DefaultRequestTimeout` восстановлен в **2 секунды**; после удаления SQL-задержки ответ снова `200`. Тестовые процессы и контейнеры остановлены.

## cURL и эффект кеша

Выполняйте по порядку на новой мигрированной БД:

```bash
curl -i http://localhost:8080/ping

curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":1000}'

curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'

curl -i http://localhost:8080/api/budgets
curl -i http://localhost:8080/api/transactions
```

Отчёт запросите дважды подряд:

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Ожидаемый ответ обоих запросов — `200` и `{"еда":450}`. В консоли Gateway видны `report summary cache miss` при первом запросе без готового ключа и `report summary cache hit` при повторном. HTTP-тела совпадают, вычисление второго отчёта выполняется через Redis. TTL ключа можно проверить командой:

```bash
docker exec cashcraft-redis redis-cli TTL report:summary:2025-09-01:2025-09-30
```

Суммы включают обе даты. Ключ живёт 30 секунд; после его истечения Ledger заново рассчитывает суммы параллельно по категориям. После записи новых расходов отчёт может оставаться прежним до истечения TTL.

Негативные проверки:

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":600,"category":"еда","date":"2025-09-10"}'

curl -i 'http://localhost:8080/api/reports/summary?from=bad&to=2025-09-30'
```

После расхода `450` при бюджете `1000` первый запрос возвращает `409`; второй — `400`.

## Тесты

Из `financial-planner/gateway`:

```bash
export TEST_DATABASE_URL="$DATABASE_URL"
go test -race -shuffle=on ./...
```

SQL/HTTP-сценарии используют отдельные временные схемы PostgreSQL и miniredis. Без `TEST_DATABASE_URL` интеграционные тесты пропускаются, unit-тесты выполняются.

HTTP-обработчики создаются конструктором `api.NewHandler(application)`, затем регистрируются через `RegisterRoutes(mux)`. Unit-тесты с подставным `ledger.Service` проверяют передачу контекста и DTO, ответы создания и списков, ошибки `400`/`409`/`500` и отказ при некорректном JSON до вызова сервиса. Эти проверки не требуют PostgreSQL.
