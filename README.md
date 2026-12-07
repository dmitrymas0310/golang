# Go: Financial Planner

Проект [financial-planner](financial-planner/README.md) содержит HTTP Gateway и доменный пакет Ledger. Модуль Gateway импортирует Ledger через локальный `replace` в `go.mod`.

Отдельные инструкции: [Ledger](financial-planner/ledger/README.md), [Gateway](financial-planner/gateway/README.md). Они включают создание БД, миграции Goose и запуск с PostgreSQL/Redis.

Новая [структура каталогов и слоёв](financial-planner/README.md#структура-и-слои) включает домен, сервис и PostgreSQL-репозитории. Gateway получает готовый `ledger.Service` через `ledger.Open(ctx)`, передаёт его в `api.NewHandler` и освобождает ресурсы через `defer closeFn()`.

## Docker Compose: Gateway и PostgreSQL (ДЗ 11)

В корне репозитория находится [docker-compose.yml](docker-compose.yml) с двумя сервисами: `db` (`postgres:18`) и `gateway`. Ledger подключён к Gateway как библиотека; его отдельный образ собирается из [ledger/Dockerfile](financial-planner/ledger/Dockerfile) и в Compose не запускается.

Оба Dockerfile используют multi-stage build: официальный `golang:1.27-alpine` соответствует версии в `go.mod`, бинарь собирается с `CGO_ENABLED=0` и `-ldflags="-s -w"`, затем копируется в `alpine:3.24`. В runtime установлены CA-сертификаты, приложение работает от пользователя `app`. Контекст сборки — весь каталог `financial-planner`, потому что Gateway использует `replace ledger => ../ledger`. Файлы модулей копируются до исходников, чтобы кешировать `go mod download`.

Потребуются Docker с Compose и [Goose](#миграции-postgresql) на хосте. Выполняйте команды из корня репозитория. Данные локального стенда: пользователь `postgres`, пароль `postgres`, БД `cashapp`.

**1. Запустить PostgreSQL и дождаться healthcheck:**

```bash
docker compose config --quiet
docker compose up -d --wait db
docker compose ps db
```

`--wait` ожидает `healthy`. Healthcheck выполняет `pg_isready`; порт БД опубликован на `127.0.0.1:5432`. Данные PostgreSQL 18 сохраняются в именованном томе `postgres_data`, подключённом к `/var/lib/postgresql` ([документация образа](https://hub.docker.com/_/postgres)).

**2. Явно применить миграции с хоста:**

```bash
export DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" up
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" status
```

Внутри сети Compose Gateway обращается к БД по имени **`db:5432`**, а Goose с хоста — через **`localhost:5432`**. Имя БД в обоих DSN — `cashapp`. Миграции выполняются этим отдельным шагом; фабрика Ledger и запуск контейнера их не запускают.

**3. Собрать и запустить Gateway:**

```bash
docker compose up -d --build --wait gateway
docker compose ps
docker compose logs gateway
```

Оба сервиса должны иметь статус `healthy`. `gateway` зависит от `db` с `condition: service_healthy`; его собственный healthcheck вызывает `wget -qO- http://localhost:8080/ping` внутри контейнера. HTTP опубликован на `8080:8080`. В стенде только два сервиса, поэтому необязательный Redis недоступен: сообщение об этом в логе ожидаемо, отчёты рассчитываются через PostgreSQL.

**4. Проверить API с хоста (примеры для новой БД):**

```bash
curl -i http://localhost:8080/ping

curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":1000}'
curl -i http://localhost:8080/api/budgets

curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2026-11-02"}'
curl -i http://localhost:8080/api/transactions
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'

curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[
    {"amount":50,"category":"еда","date":"2026-11-03"},
    {"amount":0,"category":"еда","date":"2026-11-03"},
    {"amount":100,"category":"транспорт","date":"2026-11-03"}
  ]'
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
```

`/ping` возвращает `200` и `{"message":"pong"}`. Создание бюджета и одиночной транзакции — `201`, списки и отчёт — `200`. Первый отчёт содержит `{"еда":450}`. Bulk возвращает `200` и `{"accepted":2,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}`; последний отчёт — `{"еда":500,"транспорт":100}`. В Compose Redis отсутствует, поэтому повторная сводка сразу учитывает новые записи.

**5. Проверить HTTP из контейнера:**

```bash
docker compose exec gateway wget -qO- http://localhost:8080/ping
docker compose exec gateway wget -qO- 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
```

Остановка стенда с сохранением данных:

```bash
docker compose down
```

### Отдельная проверка docker build / docker run

Из корня репозитория соберите оба образа:

```bash
docker build -f financial-planner/gateway/Dockerfile -t financial-planner-gateway:local financial-planner
docker build -f financial-planner/ledger/Dockerfile -t financial-planner-ledger:local financial-planner
```

Для ручного запуска Gateway сначала выполните шаги 1–2 выше. Если Compose Gateway уже запущен, освободите порт и запустите образ в той же сети:

```bash
docker compose stop gateway
docker run --rm --name financial-planner-gateway-manual \
  --network financial-planner_default -p 8080:8080 \
  -e 'DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable' \
  financial-planner-gateway:local
```

В другом терминале `curl http://localhost:8080/ping` должен вернуть `{"message":"pong"}`. Остановите ручной контейнер через `Ctrl+C`; для возврата к Compose выполните `docker compose up -d --wait gateway`. Имя сети указано для стандартного проекта `financial-planner`; при запуске с `docker compose -p NAME` оно будет `NAME_default`.

Ledger-образ запускает существующий CLI `./cmd/ledger`: он подключается к БД, выводит бюджеты и транзакции и завершает работу. HTTP-сервером Ledger пока не является; сервис `ledger` в Compose появится в следующем задании.

### Проверка ДЗ 11

Оба multi-stage образа успешно собраны через `docker build`. Ручной `docker run -p 8080:8080` вернул `{"message":"pong"}`. Затем в отдельном Compose-проекте выполнены 17 cURL-проверок с хоста и 4 HTTP-проверки через `wget` из контейнера: бюджеты, одиночные расходы, bulk, сводка, ошибки валидации и превышения бюджета. Оба сервиса получили `healthy`; Ledger-образ отдельно выполнил CLI без добавления сервиса в Compose. Приложения работают от пользователя `app`.

После `docker compose down` и повторного `up` данные и применённые миграции сохранились в именованном томе. Тестовые контейнеры, сеть и отдельный тестовый том после проверки удалены; собранные образы сохранены локально. Для своего стенда используйте команды выше.

## Запуск

Следующий вариант запускает Gateway непосредственно на хосте, без контейнера приложения.

Нужен Go 1.27.0. Выполните из корня репозитория:

Сначала подготовьте PostgreSQL и примените миграции из раздела ниже. В терминале Gateway задайте `DATABASE_URL` той же базы, что и у Ledger.

```bash
cd financial-planner/gateway
go run .
```

Сервер слушает `:8080`. Все ответы имеют `Content-Type: application/json; charset=utf-8`; ошибки возвращаются в формате `{"error":"описание ошибки"}`. Каждый запрос логируется с методом, путём и длительностью обработки.

## Эндпоинты

| Метод | Путь | Результат |
| --- | --- | --- |
| GET | `/ping` | `200`, `{"message":"pong"}` |
| GET | `/api/transactions` | `200`, массив `TransactionResponse`, без записей — `[]` |
| POST | `/api/transactions` | `201`, созданный `TransactionResponse` |
| POST | `/api/transactions/bulk?workers=4` | `200`, сводка импорта JSON-массива: `accepted`, `rejected`, `errors` |
| GET | `/api/budgets` | `200`, массив `BudgetResponse`, без записей — `[]` |
| POST | `/api/budgets` | `201`, сохранённый `BudgetResponse`; бюджет той же категории заменяется |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | `200`, суммы по категориям, Redis TTL 30 секунд |
| PUT | `/api/budgets` | Заглушка, `501 Not Implemented` |

Транзакция принимается с полями `amount`, `category`, `description`, `date`. Сумма должна быть положительной, категория — непустой, дата — строкой `YYYY-MM-DD`. Ответ содержит сгенерированный PostgreSQL `id` и остальные поля. Список транзакций сортируется по дате и ID по убыванию.

Для [пакетного импорта](financial-planner/gateway/README.md#пакетный-импорт-транзакций) передайте массив таких объектов в `/api/transactions/bulk`. По умолчанию работают 4 воркера; `?workers=N` принимает значения от 1 до 32. Ответ содержит числа принятых и отклонённых записей и ошибки с индексами исходного массива, начиная с нуля.

Бюджет принимается с полями `category`, `limit`. Категория должна быть непустой, лимит — положительным. Ответ содержит `category`, `limit`, `period`; период не задаётся этим запросом и остаётся пустой строкой.

Бюджет сохраняется через UPSERT по категории, список сортируется по категории. Для категории без бюджета расходы разрешены без лимита. Проверка лимита и вставка выполняются в одной SQL-транзакции с блокировкой строки бюджета, денежное сравнение выполняется сервисом через десятичные представления значений (`math/big.Rat`), хранение — в `NUMERIC`.

Статусы ошибок: `400` — некорректный JSON или валидация, `409` — превышение бюджета, `500` — внутренняя ошибка. Неизвестные пути возвращают `404`, неподдерживаемые методы — `405`.

Отчёт `GET /api/reports/summary` принимает обязательные даты `from` и `to` в формате `YYYY-MM-DD`; обе границы включены. Ответ `200 OK` содержит JSON-объект с суммами расходов по категориям, без расходов — `{}`. Некорректные даты или `from > to` возвращают `400`. Пример запроса и ответа приведён ниже, подробности — в [README Gateway](financial-planner/gateway/README.md#сводка-по-категориям).

## Таймауты запросов

Все маршруты Gateway используют таймаут **2 секунды**. Он задаётся константой `DefaultRequestTimeout` в [timeout_middleware.go](financial-planner/gateway/internal/api/timeout_middleware.go):

```go
const DefaultRequestTimeout = 2 * time.Second
```

Чтобы изменить лимит, измените константу и пересоберите и перезапустите Gateway, например командой `go run .` из `financial-planner/gateway`. Middleware передаёт контекст запроса в Ledger и SQL; более ранняя отмена родительского контекста сохраняется. При превышении лимита API возвращает:

```http
HTTP/1.1 504 Gateway Timeout
Content-Type: application/json; charset=utf-8

{"error":"request timed out"}
```

При отмене запроса используется тот же код `504` и `{"error":"request canceled"}`, если соединение ещё доступно. Расчёт, SQL-запросы и heartbeat прекращают работу по контексту; частичный отчёт не возвращается и не кешируется.

## Примеры cURL

Выполняйте команды по порядку после запуска Gateway с новой мигрированной БД. Флаг `-i` показывает статус и заголовки.

Проверка сервера (`200`):

```bash
curl -i http://localhost:8080/ping
```

Создание бюджета (`201`):

```bash
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":1000}'
```

Создание транзакции (`201`):

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'
```

Получение списков (`200`):

```bash
curl -i http://localhost:8080/api/transactions
curl -i http://localhost:8080/api/budgets
```

Отчёт за сентябрь дважды подряд (`200`):

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

После приведённой транзакции оба ответа содержат `{"еда":450}`. В консоли Gateway видны `report summary cache miss` для первого запроса без готового ключа и `report summary cache hit` для второго. Неверные или отсутствующие `from`/`to` возвращают `400`.

Пример HTTP-ответа отчёта после добавленной выше транзакции:

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8

{"еда":450}
```

Ошибка валидации (`400`, положительная сумма обязательна):

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":0,"category":"еда","description":"ланч","date":"2025-09-10"}'
```

Превышение бюджета после транзакции `450` при лимите `1000` (`409`, `{"error":"budget exceeded"}`):

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":600,"category":"еда","description":"ужин","date":"2025-09-10"}'
```

Данные сохраняются в PostgreSQL между перезапусками сервисов. Ledger и Gateway используют общую БД при одинаковом DSN. CLI Ledger читает существующие бюджеты и расходы и выводит их в консоль; демонстрационные записи и `budgets.json` автоматически не загружаются.

## Пакетный импорт транзакций

`POST /api/transactions/bulk` принимает JSON-массив транзакций с теми же полями, что одиночный POST: обязательные `amount` (положительное число), `category` (непустая строка), `date` (`YYYY-MM-DD`) и необязательное `description` (строка).

Необязательный query-параметр `workers` задаёт число воркеров: **4 по умолчанию**, допустимый диапазон — **1–32**. Фактически запускается не больше воркеров, чем элементов массива. Значения определены в `DefaultImportWorkers` и `MaxImportWorkers` в [Ledger](financial-planner/ledger/internal/service/import.go).

Пример для категории «импорт», для которой не установлен бюджет:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[
    {"amount":450,"category":"импорт","description":"ланч","date":"2026-11-02"},
    {"amount":0,"category":"импорт","date":"2026-11-02"}
  ]'
```

Ответ:

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8

{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}
```

`accepted` — число сохранённых записей, `rejected` — число отклонённых, `errors` — все ошибки с индексом исходного элемента (с нуля) и сообщением. Ошибки сортируются по индексу; без ошибок возвращается `[]`. Завершённый импорт возвращает **200 OK**, даже если отклонены все элементы; `accepted + rejected` равно размеру входного массива.

Пример с числом воркеров по умолчанию и пустым массивом:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk' \
  -H 'Content-Type: application/json' \
  -d '[]'
```

Ответ `200`: `{"accepted":0,"rejected":0,"errors":[]}`. Некорректный JSON или параметр `workers` (например, `?workers=0`) возвращает `400` с JSON-ошибкой до импорта. Ошибки валидации отдельных транзакций и превышение бюджета включаются в `rejected`.

Общий таймаут — **2 секунды**. При его превышении API возвращает **504** с `{"error":"request timed out"}`, при отмене — **504** с `{"error":"request canceled"}`, если соединение доступно. Уже сохранённые записи остаются в БД; Ledger возвращает Gateway частичную сводку и ошибку контекста, а Gateway логирует счётчики. Подробные правила описаны в [README Gateway](financial-planner/gateway/README.md#пакетный-импорт-транзакций).

## Миграции PostgreSQL

Каталог миграций: `financial-planner/ledger/migrations`. Каждая SQL-миграция [Goose](https://github.com/pressly/goose) содержит создание (`-- +goose Up`) и откат (`-- +goose Down`):

- `00001_create_budgets.sql` создаёт `budgets`: `id SERIAL PRIMARY KEY`, уникальная обязательная `category`, положительный `limit_amount NUMERIC(14,2)`.
- `00002_create_expenses.sql` создаёт `expenses`: `id SERIAL PRIMARY KEY`, ненулевой `amount NUMERIC(14,2)`, обязательные `category` и `date DATE`, необязательная `description`.

Установка утилиты:

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.29.0
export PATH="$(go env GOPATH)/bin:$PATH"
goose -version
```

Запустите PostgreSQL и заранее создайте базу `cashapp`. Из корня репозитория укажите DSN своей локальной БД (ниже значения по умолчанию Ledger):

```bash
export DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
for migration_file in financial-planner/ledger/migrations/*.sql; do
  goose -dir "$migration_file" validate
done
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" up
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" status
```

Откат последней миграции:

```bash
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" down
```

Первый `down` удаляет `expenses`, повторный — `budgets`. Для отката обеих миграций сразу:

```bash
goose -dir financial-planner/ledger/migrations postgres "$DATABASE_URL" down-to 0
```

Откат удаляет соответствующие таблицы вместе с данными. Миграции применяются перед первым запуском Ledger и после изменения схемы; приложение не запускает их автоматически.

## Подключение Ledger к PostgreSQL

Фабрика `ledger.Open(ctx)` читает окружение через `ledger/internal/db`, вызывает `sql.Open("pgx", dsn)` и `PingContext(ctx)`, собирает репозитории и сервис. Gateway и CLI передают стартовый контекст с таймаутом 5 секунд. Фабрика возвращает `(service, closeFn, err)`; после успеха вызывается `defer closeFn()`. Gateway передаёт готовый `ledger.Service` в HTTP-обработчики и не обращается к БД напрямую. При ошибке запуска процесс логирует её и завершается с ненулевым кодом. Миграции фабрика не запускает.

Приоритет имеет непустой `DATABASE_URL`. Если его нет, DSN собирается из переменных `DB_HOST` (`localhost`), `DB_PORT` (`5432`), `DB_USER` (`postgres`), `DB_PASS` (`postgres`, если переменная не задана), `DB_NAME` (`cashapp`) с `sslmode=disable`. Явно пустой `DB_PASS` сохраняется. Для других настроек SSL используйте полный `DATABASE_URL`.

Порядок запуска: PostgreSQL и Redis → `goose ... up` → Ledger → Gateway. После успешного `up` в том же терминале:

```bash
cd financial-planner/ledger
go run ./cmd/ledger
```

Затем в другом терминале из корня репозитория:

```bash
cd financial-planner/gateway
go run .
```

Для проверки API выполните cURL-примеры выше. Переменные окружения должны быть заданы в обоих терминалах сервисов; `.env` автоматически не читается. Для Goose передавайте DSN той же базы, даже если Ledger использует отдельные `DB_*`.

Ledger возвращает ошибки чтения и записи из БД; Gateway отображает внутренние ошибки в `500` с прежним JSON-форматом. `AddTransaction(Transaction) error` сохранена; `CreateTransaction(Transaction) (Transaction, error)` дополнительно возвращает сохранённую запись с ID для HTTP-ответа. `ListBudgets` и `ListTransactions` возвращают срез и ошибку.

## Redis-кеш отчётов

Запуск Redis 7:

```bash
docker run -p 127.0.0.1:6379:6379 --name cashcraft-redis -d redis:7-alpine
docker exec cashcraft-redis redis-cli PING
```

Пакет `ledger/internal/cache` использует официальный клиент `github.com/redis/go-redis/v9`. Конфигурация читается из `REDIS_ADDR` (по умолчанию `localhost:6379`), `REDIS_DB` (`0`, неотрицательное целое), `REDIS_PASSWORD` (пустая строка). `ledger.Open(ctx)` создаёт отдельный клиент кеша приложения и логирует успешный `PING`; возвращённая `closeFn` освобождает PostgreSQL и Redis. При недоступном Redis сервис продолжает использовать PostgreSQL.

`service.GetReportSummary(ctx, from, to) ([]ledger.ReportSummary, error)` для сервиса, возвращённого `ledger.Open` принимает даты `YYYY-MM-DD`, включая обе границы. Ledger получает уникальные категории расходов за период, запускает для каждой отдельную горутину суммирования и ждёт все результаты через `sync.WaitGroup`. Работники используют дочерний контекст запроса; результат сортируется по категории только после их завершения. Каждый элемент содержит `category` и `total`:

```go
summary, err := application.GetReportSummary(ctx, "2026-11-01", "2026-11-30")
```

```json
[{"category":"Food","total":450}]
```

HTTP-эндпоинт Gateway преобразует этот срез в объект `{"Food":450}`, пустой результат — в `{}`. Некорректные даты возвращают `400`, таймаут или отмена — `504` с JSON-ошибкой.

Ключ `report:summary:<from>:<to>` хранит JSON с TTL **30 секунд**. Попадание возвращает результат из Redis; промах запускает параллельный расчёт по категориям и сохраняет только полный успешный результат. Пустой отчёт хранится как `[]`. Повреждённый кеш или ошибка Redis приводят к чтению PostgreSQL. После изменения расходов уже закешированный отчёт обновляется по истечении TTL.

## Тесты и покрытие

Из корня репозитория проверьте каждый модуль отдельно:

Для SQL- и HTTP-интеграционных тестов в каждом тестовом терминале задайте:

```bash
export TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
```

Роли нужно право `CREATE SCHEMA`: тесты создают отдельную схему для каждого сценария, применяют те же SQL-миграции и удаляют эту схему в `t.Cleanup()`. Общие таблицы БД не очищаются. Если `TEST_DATABASE_URL` не задана, интеграционные тесты пропускаются, а unit-тесты выполняются.

Кеш проверяется через `miniredis`, включая hit/miss, авторизацию и TTL без ожидания таймера. Проверки SQL-агрегации отчётов используют `TEST_DATABASE_URL`; внешний Redis для тестов не требуется.

```bash
cd financial-planner/gateway
go test ./... -cover -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html
go tool cover -func=cover.out
```

```bash
cd financial-planner/ledger
go test ./... -cover -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html
go tool cover -func=cover.out
```

Каждый блок запускайте из корня репозитория в отдельном терминале. В каталоге модуля создаются `cover.out` и `cover.html`; HTML-отчёт можно открыть браузером. Эти файлы исключены из Git.

Покрытие тестами (операторов), зафиксированное до добавления подключения к БД:

| Область | Покрытие |
| --- | --- |
| Ledger, все пакеты модуля | 47,7% |
| Gateway, все пакеты модуля | 75,8% |
| Доменный пакет `ledger` | 82,6% |
| HTTP-пакет `gateway/internal/api` | 90,2% |

Итоги модулей соответствуют строке `total` из `go tool cover -func=cover.out` и включают точки входа `main` с покрытием 0%. Значения отдельных пакетов выводит `go test`.

`go test -v ./...` показывает сгруппированные подслучаи. `go test -race -shuffle=on -count=3 ./...` в каждом модуле проверяет гонки и повторяемость сценариев. Независимые unit-подтесты используют `t.Parallel()`, интеграционные сценарии остаются последовательными из-за общего указателя `ledger.DB`. `Reset() error` очищает таблицы текущей схемы через `TRUNCATE ... RESTART IDENTITY` и предназначен только для тестов.

Запуск демонстрационной команды Ledger из каталога `financial-planner/ledger`:

```bash
go run ./cmd/ledger
```
