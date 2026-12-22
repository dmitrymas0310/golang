# Financial Planner

Система аналитики личных трат: HTTP Gateway → gRPC Ledger / Auth → PostgreSQL и Redis. Три независимых Go-модуля находятся в `financial-planner/`. Gateway преобразует HTTP DTO в gRPC и проверяет JWT; Ledger содержит домен, сервисы и PostgreSQL-репозитории; Auth регистрирует пользователей, проверяет пароли и выдаёт токены.

## Локальный запуск

Нужны Docker Compose, Make, OpenSSL и Goose. Для разработки — Go 1.27; для генерации — protoc и Go-плагины.

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.29.0
cp .env.example .env
openssl rand -hex 32
```

Вставьте полученное случайное значение в `JWT_SECRET` в `.env`. Секрет должен быть одинаковым для Auth, Gateway и Ledger. `.env` не коммитится; пустой секрет останавливает запуск. Затем:

```bash
make migrate-up
make compose-up
curl http://localhost:8080/ping
curl http://localhost:8080/ready
docker compose ps
```

`make compose-up` самостоятельно выполняет `migrate-up`, собирает и запускает пять компонентов: `db`, `redis`, `auth`, `ledger`, `gateway`. Миграции выполняются Goose с хоста, до старта приложений. PostgreSQL хранит данные в именованном томе; Redis — необязательный кеш с TTL. Порты gRPC Auth/Ledger и Redis не публикуются наружу; HTTP-метрики Ledger доступны с хоста на `127.0.0.1:9090`. Gateway ждёт готовности обоих gRPC-сервисов; `/ready` проверяет также доступ к БД. `/ping` проверяет только HTTP-процесс.

```bash
make logs                 # gateway, ledger, auth, db, redis
make compose-down         # останавливает стенд, сохраняет данные PostgreSQL
```

## Авторизация и API

[OpenAPI 3.0](financial-planner/gateway/internal/api/openapi.json) доступен также по `GET /openapi.json`; файл можно импортировать в Swagger Editor/Postman. Публичные маршруты: `/auth/register`, `/auth/login`, `/ping`, `/ready`, `/openapi.json`. Все `/api/*` требуют `Authorization: Bearer <JWT>`.

Регистрация возвращает `201`, вход — `200`. Ответ: `{"access_token":"...","token_type":"Bearer","expires_in":3600}`. Email нормализуется, пароль должен содержать 8–72 байта. Хранятся bcrypt-хеши, пароль и токен не выводятся в логи. [bcrypt](https://pkg.go.dev/golang.org/x/crypto/bcrypt) и [проверка JWT](https://golang-jwt.github.io/jwt/usage/parse/) используют готовые библиотеки. Проверяются HS256, подпись, срок действия, issuer, audience и subject; Ledger повторно проверяет токен в gRPC-interceptor.

```bash
curl -i -X POST http://localhost:8080/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"demo@example.com","password":"Demo-password-123"}'
curl -i -X POST http://localhost:8080/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"demo@example.com","password":"Demo-password-123"}'
export TOKEN='вставьте access_token из ответа'

curl -i -X POST http://localhost:8080/api/budgets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":1000}'
curl -i http://localhost:8080/api/budgets -H "Authorization: Bearer $TOKEN"
curl -i -X POST http://localhost:8080/api/transactions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2026-11-02"}'
curl -i http://localhost:8080/api/transactions -H "Authorization: Bearer $TOKEN"
```

Бюджеты, расходы и ключи кеша разделены по пользователю. Миграция 00003 оставляет старые учебные записи в области `legacy`: новые аккаунты их не получают. Лимит бюджета действует на расходы категории **за всё время**, период бюджета пока не хранится. Отсутствие бюджета означает отсутствие лимита. Проверка лимита и вставка выполняются в SQL-транзакции с блокировкой бюджета; превышение даёт 409 без вставки.

Список бюджетов кешируется целиком в JSON на **30 секунд** (`service.BudgetCacheTTL`), ключ — `user:<user_id>:budgets:list`. Первый GET читает PostgreSQL и заполняет Redis, повторный использует кеш; в логах Ledger видны `budgets cache miss` / `budgets cache hit`. Успешный POST бюджета удаляет только кеш текущего пользователя (`budgets cache invalidated`); неуспешная запись кеш не сбрасывает.

Redis хранит случайную версию списка в `user:<user_id>:budgets:list:version`. Читатель атомарно получает данные и версию перед чтением PostgreSQL; заполнение кеша разрешено только при совпадении версии. Успешная запись бюджета атомарно меняет версию и удаляет JSON через Lua. Поэтому старое чтение не восстанавливает кеш после сброса на другой реплике Ledger. Шардовых локов нет: медленное обращение к Redis одного пользователя не блокирует запросы другого.

Ошибки Redis или повреждённый JSON приводят к чтению из PostgreSQL. Ошибка сброса кеша не отменяет уже сохранённый бюджет; в этом случае строгой согласованности нет, TTL ограничивает срок жизни кешированных значений. После успешного commit сброс получает отдельный таймаут 500 мс и выполняется даже при отмене исходного запроса. Проверка лимита при добавлении расхода всегда читает БД в SQL-транзакции, а `/ready` проверяет БД напрямую, обходя кеш.

Redis-клиент создаётся без обязательного стартового `PING`. Если Redis недоступен, запросы используют БД; следующие обращения автоматически подключатся после восстановления Redis без рестарта Ledger. Redis-операции ограничены 500 мс и более коротким дедлайном запроса; Compose не требует готовности Redis для старта Ledger.

Метрики кеша бюджетов доступны в формате Prometheus на отдельном HTTP-порту Ledger (`METRICS_PORT=9090`, публикация Compose — `METRICS_BIND_ADDR=127.0.0.1`):

```bash
curl http://localhost:9090/metrics
```

- `ledger_budget_cache_requests_total{result="hit|miss"}` — попадания и промахи. Ошибка Redis или JSON тоже считается промахом, поскольку запрос идёт в БД.
- `ledger_budget_cache_errors_total{operation="read|write|invalidate"}` — ошибки кеша.
- `ledger_budget_cache_rejected_fills_total` — заполнения, отклонённые из-за смены или потери версии.

Счётчики относятся к процессу, сбрасываются при его рестарте и не содержат user_id в метках. В Prometheus следует опрашивать каждую реплику Ledger. Доля попаданий за пять минут:

```promql
sum(rate(ledger_budget_cache_requests_total{result="hit"}[5m]))
/
sum(rate(ledger_budget_cache_requests_total[5m]))
```

| Метод | Путь | Результат |
| --- | --- | --- |
| POST / GET | `/api/budgets` | Установить бюджет (`201`) / список (`200`) |
| POST / GET | `/api/transactions` | Добавить расход (`201`) / список (`200`) |
| GET | `/api/reports/summary?from=...&to=...` | Суммы по категориям, прежний формат |
| GET | `/api/reports/details?from=...&to=...` | Общий итог и использование бюджетов |
| POST | `/api/transactions/bulk?workers=4` | Конкурентный импорт JSON-массива |
| POST | `/api/transactions/import.csv?workers=4` | Импорт UTF-8 CSV |
| GET | `/api/transactions/export.csv` | CSV всех расходов текущего пользователя |

## Отчёты

```bash
curl 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30' \
  -H "Authorization: Bearer $TOKEN"
curl 'http://localhost:8080/api/reports/details?from=2026-11-01&to=2026-11-30' \
  -H "Authorization: Bearer $TOKEN"
```

Summary возвращает `{"еда":450}`, пустой — `{}`. Обе границы даты включены. Details возвращает:

```json
{"total":450,"categories":[{"category":"еда","total":450,"limit":1000,"used_percent":45}]}
```

Процент — расходы за запрошенный интервал / текущий лимит × 100. Категории с бюджетом и без расходов также включаются с нулевой суммой. Для категории без бюджета `limit` и `used_percent` равны `null`.

Суммы категорий рассчитываются параллельно с `WaitGroup`; heartbeat работает раз в 400 мс и завершается вместе с расчётом. Redis кеширует успешную сводку по пользователю и периоду на 30 секунд. В логах Ledger видны `report summary cache miss` и `report summary cache hit`. Повторный запрос использует кеш; после новых расходов прежняя сводка может сохраняться до истечения TTL. При недоступном Redis расчёт идёт через PostgreSQL.

## Bulk и CSV

```bash
curl -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '[{"amount":50,"category":"еда","date":"2026-11-03"},{"amount":0,"category":"еда","date":"2026-11-03"}]'
curl -X POST 'http://localhost:8080/api/transactions/import.csv?workers=4' \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: text/csv' \
  --data-binary @google-sheets/transactions.csv
curl http://localhost:8080/api/transactions/export.csv \
  -H "Authorization: Bearer $TOKEN" -o transactions.csv
```

Оба импорта возвращают 200 после завершения, включая частичный или полный отказ:

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}
```

В Ledger работает пул с каналами jobs/results, `WaitGroup`, атомарными счётчиками и отдельным коллектором. По умолчанию 4 воркера, допустимы 1–32. `errors` всегда массив; индексы с нуля и отсортированы.

CSV: обязательные заголовки `amount,category,description,date` в любом порядке, разделитель — запятая, сумма с десятичной точкой, дата YYYY-MM-DD. Дополнительные столбцы (включая `id`, `status`, `send`) игнорируются. Максимум HTTP-тела — 1 MiB. Индекс ошибки — номер записи без заголовка; пустые строки не считаются записями. Ошибки чисел/валидации отклоняют соответствующую запись; повреждённая структура CSV или заголовок дают 400 до сохранения. Экспорт содержит `id,amount,category,description,date` и корректное CSV-экранирование запятых/кавычек.

Импорты не идемпотентны: повторная отправка создаёт новые записи. При отмене уже сохранённые строки остаются в БД; HTTP 504 содержит только ошибку. Перед повтором проверьте список транзакций.

## Ошибки, таймауты и остановка

Ошибки: `{"error":"..."}`. `InvalidArgument` → 400, `Unauthenticated` → 401, превышение бюджета (`FailedPrecondition`/`Aborted`) → 409, `DeadlineExceeded` → 504, остальные ошибки Ledger → 500. Auth: дубликат email → 409, неверные учётные данные → 401. Внутренние SQL-подробности не передаются клиенту.

`REQUEST_TIMEOUT=2s`: middleware передаёт контекст через gRPC в сервисы и Context-варианты SQL. Таймаут возвращает `504 {"error":"request timed out"}`, отмена — `504 {"error":"request canceled"}`. Все начатые работники завершаются; heartbeat останавливается. `/ready` при недоступных зависимостях возвращает 503.

При SIGINT/SIGTERM Gateway ждёт активные запросы и закрывает gRPC-клиенты; Auth и Ledger выполняют GracefulStop, затем при необходимости Stop. Ресурсы БД/Redis закрываются. `SHUTDOWN_TIMEOUT` ограничивает ожидание.

## Конфигурация и Make

Бинарные приложения читают окружение процесса. Make и Compose читают `.env` (или `ENV_FILE`); используйте формат KEY=VALUE из примера. Аргументы Make имеют приоритет: `make HTTP_PORT=8088 compose-up`. Внутри Compose используются имена `db`, `redis`, `auth`, `ledger`; Gateway не получает DSN PostgreSQL.

| Переменные | Значение по умолчанию / назначение |
| --- | --- |
| `JWT_SECRET` | Обязательный случайный секрет ≥32 байт; без значения по умолчанию |
| `JWT_TTL` | 1h; разрешено 1s–24h |
| `DATABASE_URL` | DSN PostgreSQL с хоста для Goose / нативных процессов |
| `LEDGER_DATABASE_URL`, `AUTH_DATABASE_URL` | DSN БД внутри Compose |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | postgres / postgres / cashapp — локальные примеры |
| `POSTGRES_IMAGE`, `REDIS_IMAGE` | postgres:18 / redis:7-alpine |
| `DB_BIND_ADDR`, `DB_PORT` | 127.0.0.1:5432 — доступ Goose с хоста |
| `HTTP_BIND_ADDR`, `HTTP_PORT` | 0.0.0.0:8080 — публикация HTTP |
| `GRPC_PORT`, `AUTH_GRPC_PORT` | 50051 / 50052 |
| `METRICS_PORT`, `METRICS_BIND_ADDR` | 9090 / 127.0.0.1 — HTTP-метрики Ledger, bind используется Compose |
| `LEDGER_ADDR`, `AUTH_ADDR` | localhost:50051 / localhost:50052 для нативного Gateway |
| `LEDGER_COMPOSE_ADDR`, `AUTH_COMPOSE_ADDR` | ledger:50051 / auth:50052; передаются контейнеру Gateway |
| `REDIS_ADDR`, `REDIS_COMPOSE_ADDR` | localhost:6379 / redis:6379; второй адрес использует Compose |
| `REDIS_DB`, `REDIS_PASSWORD` | 0 / пусто; стандартный контейнер Redis работает без пароля во внутренней сети |
| `REQUEST_TIMEOUT`, `READINESS_TIMEOUT` | 2s / 500ms |
| `STARTUP_TIMEOUT`, `SHUTDOWN_TIMEOUT` | 5s / 5s |
| `READ_HEADER_TIMEOUT`, `IDLE_TIMEOUT` | 5s / 60s |
| `STOP_GRACE_PERIOD` | 10s |
| `TEST_DATABASE_URL` | Включает SQL-интеграционные тесты в отдельных схемах |
| `COMPOSE_PROJECT_NAME` | financial-planner |

Если используется внешний Redis с паролем, задайте его адрес и `REDIS_PASSWORD`; изменение одной этой переменной не включает пароль на стандартном контейнере Redis.

| Цель | Действие |
| --- | --- |
| `make build` | bin/gateway, bin/ledger, bin/auth |
| `make test` | go test ./... во всех трёх модулях; `TEST_FLAGS='-race'` включает детектор гонок |
| `make coverage` | -race и cover.out в каждом модуле |
| `make migrate-up` | Поднять БД, дождаться healthy, применить Goose |
| `make migrate-down` | Откатить последнюю миграцию; может удалить данные |
| `make compose-up / compose-down` | Поднять / остановить стенд, сохранив том PostgreSQL |
| `make logs` | Поток логов всех пяти компонентов |
| `make proto` | Локальные protobuf/gRPC-пакеты в соответствующих модулях |

Миграция пользователей меняет уникальность бюджета на `(user_id, category)`. Её откат откажет при совпадении категорий разных пользователей вместо удаления этих данных. Откаты выполняйте на тестовой БД или после резервного копирования.

Для генерации:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
make build
```

Для запуска бинарей загрузите `.env` в окружение (`set -a; . ./.env; set +a`). В разных терминалах запустите `./bin/auth`, `./bin/ledger`, затем `./bin/gateway`; нужна БД с миграциями, а для кеша — доступный Redis. Контракт находится в `proto/auth/v1` и `proto/ledger/v1`; копии кода генерируются локально, без общего Go-модуля.

## Проверки и Google Таблицы

```bash
make coverage TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
API_URL=http://localhost:8080 python3 scripts/smoke.py
```

Без TEST_DATABASE_URL SQL-тесты пропускаются. Smoke требует Python 3, создаёт два тестовых аккаунта и данные; проверяет 39 HTTP-сценариев, включая авторизацию, CSV, отчёты и изоляцию пользователей. Токены и пароли не печатаются. `cover.out` — локальные артефакты, воспроизводимые командой `make coverage`; для просмотра: `cd financial-planner/ledger && go tool cover -html=cover.out` (аналогично для Gateway/Auth).

[Настройка Google Таблицы, Apps Script и сценарий демонстрации](google-sheets/README.md). Скрипт и шаблоны подготовлены локально; для выполнения UrlFetchApp нужен доступный из интернета HTTPS-адрес Gateway. В этой версии реальная облачная таблица и публичный сервер не создавались.

[Порядок публикации на сервере](docs/deployment.md). [Результаты проверок и границы готовности](docs/verification.md).
