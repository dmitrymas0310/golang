# Ledger

Ledger хранит бюджеты и расходы в PostgreSQL. `SetBudget` выполняет UPSERT по категории; добавление расхода проверяет бюджет в SQL-транзакции. Отчёты по категориям кешируются в Redis на **30 секунд**. Gateway использует этот пакет, сохраняя прежние HTTP-эндпойнты бюджетов и транзакций.

Нужны Go 1.27.0 и Docker. Команды подготовки ниже выполняются из каталога `financial-planner`.

## Доменный слой

Пакет `internal/domain` содержит сущности `Budget`, `Transaction`, результат отчёта `ReportSummary`, методы валидации сущностей, контракты репозиториев, `Validatable` и ошибки предметной области. Он не зависит от SQL, Redis, HTTP или пакета `ledger`.

Контракты доступа к данным принимают `context.Context` и возвращают доменные сущности:

| Интерфейс | Метод | Назначение |
| --- | --- | --- |
| `BudgetRepository` | `Upsert` | Добавить бюджет или обновить его по категории |
| `BudgetRepository` | `GetByCategory` | Получить бюджет; при отсутствии — `ErrBudgetNotFound` |
| `BudgetRepository` | `List` | Перечислить все бюджеты |
| `TransactionRepository` | `Add` | Сохранить расход и вернуть запись с ID |
| `TransactionRepository` | `List` | Перечислить все расходы |
| `TransactionRepository` | `SumByCategory` | Посчитать сумму расходов категории за всё время; без расходов — 0 |
| `ReportRepository` | `Summary` | Получить суммы по категориям за включённый интервал дат |

## PostgreSQL-репозитории

Пакет `internal/repository/pg` реализует доменные интерфейсы: `NewBudgetRepository` создаёт репозиторий бюджетов, `NewTransactionRepository` — расходов, `NewReportRepository` — отчётов. Подключение передаётся через конструктор; пакет не открывает БД сам и не зависит от HTTP, Gateway или корневого пакета `ledger`.

Конструкторы принимают `DBTX`: подходят как `*sql.DB`, так и `*sql.Tx`. Методы используют переданный `context.Context`, возвращают ошибки с сохранением причины через `%w`, закрывают результаты выборок и проверяют ошибки чтения. `GetByCategory` переводит `sql.ErrNoRows` в `domain.ErrBudgetNotFound`. Списки сохраняют сортировку: бюджеты — по категории, расходы — по дате и ID по убыванию. `NULL` в описании расхода читается как пустая строка. Денежные суммы записываются строкой в `NUMERIC`; суммирование выполняется в PostgreSQL, а результат возвращается как `float64`, согласно доменному контракту. Поле `Period` пока не хранится в SQL-схеме.

Репозиторий расходов сам бюджет не проверяет. `pg.UnitOfWork` реализует доменный контракт `UnitOfWork`: открывает SQL-транзакцию с `READ COMMITTED`, предоставляет связанные с ней репозитории и выполняет commit или rollback. Внутри этого сценария `GetByCategory` использует `FOR UPDATE`, поэтому проверка бюджета и запись расхода остаются атомарными при параллельных запросах. Обычный поиск бюджета вне `UnitOfWork` не блокирует строку.

Публичные `ledger.Budget`, `ledger.Transaction` и `ledger.Validatable` — псевдонимы доменных типов. Они сохраняют совместимость Gateway и CLI; другой модуль не может напрямую импортировать `ledger/internal/domain`. Тесты валидации находятся рядом с сущностями в `internal/domain` и не требуют БД.

## Сервисный слой

Пакет `internal/service` описывает интерфейс приложения `Service`: `SetBudget`, `ListBudgets`, `AddTransaction`, `ListTransactions`. Конструктор `service.New` принимает доменные интерфейсы двух репозиториев и `UnitOfWork`; пакет не импортирует PostgreSQL, SQL, Redis или HTTP.

Сервис валидирует бюджет перед сохранением. При добавлении расхода он сначала валидирует сущность, затем внутри `UnitOfWork` получает бюджет и сумму расходов категории. Если сумма с новым расходом превышает лимит, возвращается `domain.ErrBudgetExceeded` без вставки. При отсутствии бюджета расходы разрешены без лимита. Денежное сравнение использует `math/big.Rat` с десятичными представлениями значений: `0.1 + 0.2` при лимите `0.3` разрешено. Входящая сумма сравнивается до округления при записи, как и в прежней реализации. Контракты пока используют `float64`, поэтому точность самих данных остаётся ограничена этим типом.

Ошибки валидации распознаются через `errors.Is(err, service.ErrValidation)`; исходный текст и причина сохраняются в `ValidationError`. Сущности отклоняют `NaN` и бесконечные суммы. Ошибки репозиториев и отмена контекста возвращаются вызывающему коду.

Для Gateway интерфейс опубликован как `ledger.Service` и включает также `GetReportSummary`. Фабрика `ledger.Open(ctx)` возвращает готовое приложение. Экземпляр передаётся в `api.NewHandler(application).RegisterRoutes(mux)`; все HTTP-обработчики вызывают его методы с `r.Context()`. HTTP-слой отображает `ledger.ErrValidation` в `400`; разбор JSON и преобразование HTTP DTO остаются в Gateway. Отчёт реализован в `internal/service` как отдельный `ReportService`: он проверяет диапазон дат, читает и обновляет кеш через интерфейс `ReportCache` и получает данные через доменный `ReportRepository`. SQL-агрегация находится в `internal/repository/pg/report.go`. Формат ответа, ключи кеша и TTL 30 секунд сохранены.

## Направление зависимостей

Проверено по production-импортам `go list` в обоих модулях:

| Слой | Зависимости внутри проекта | Граница |
| --- | --- | --- |
| `internal/domain` | Нет | Сущности и контракты; без HTTP, SQL и конкретных хранилищ |
| `internal/service` | `internal/domain` | Бизнес-правила и отчёты; репозитории и кеш передаются как интерфейсы |
| `internal/repository/pg` | `internal/domain` | Реализации доменных контрактов на PostgreSQL; без сервиса и Gateway |
| Сборка в публичном пакете `ledger` | Сервис, репозитории, подключение БД, Redis | Фабрика связывает конкретные реализации и возвращает интерфейс |
| Gateway | Публичный пакет `ledger`, собственный HTTP-пакет | Фабрика, интерфейс, типы и ошибки; без SQL и деталей хранения |

`applicationService` объединяет интерфейсы основного сервиса и отчётов и не хранит SQL-подключение. Корневые пакетные функции остаются адаптерами старого API; рабочие HTTP-обработчики используют только переданный `Service`. Код Ledger не импортирует Gateway.

Тест `TestArchitectureDependencies` в `architecture_test.go` проверяет границы локальных импортов, запрет инфраструктурных импортов во внутренних слоях, отсутствие зависимости Ledger от Gateway и использование Gateway только разрешённого публичного API. Он также запрещает Gateway обращаться к старым пакетным операциям и глобальным ресурсам. Проверка охватывает production-файлы: интеграционные тесты и `testutil` выступают внешним слоем сборки тестового окружения.

Из каталога `financial-planner/ledger`:

```bash
go test . -run '^TestArchitectureDependencies$'
```

## Фабрика и ресурсы

Фабрика `Open(ctx context.Context) (Service, func(), error)` находится в `ledger/app.go`. Она читает конфигурацию PostgreSQL через `internal/db`, создаёт пул, передаёт `ctx` в `PingContext`, создаёт репозитории и сервис, затем подключает необязательный Redis. Миграции внутри фабрики не выполняются.

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
application, closeFn, err := ledger.Open(ctx)
cancel()
if err != nil {
    return err
}
defer closeFn()

// В Gateway:
api.NewHandler(application).RegisterRoutes(mux)
```

При ошибке подключения возвращаются `nil, nil, err`; созданные ресурсы закрываются. Недоступный Redis не мешает работе отчётов через PostgreSQL, но отменённый стартовый контекст прерывает запуск. После успешного запуска этот контекст можно отменить: последующие операции используют свои контексты запросов.

Каждое приложение владеет своим пулом PostgreSQL и клиентом Redis. `closeFn` закрывает оба ресурса и безопасна при повторном вызове. Gateway вызывает её через `defer` внутри `run`, до передачи ошибки в `main` и `log.Fatal`. CLI Ledger также использует фабрику. Gateway не импортирует SQL-драйверы и репозитории и не обращается к глобальным подключениям.

`DB`, `InitDB`, `InitCache`, `NewService(connection)` и пакетные операции сохранены для совместимости; основной путь запуска использует `Open`. Пакетный кеш старого API не заменяется и не закрывается фабрикой.

## PostgreSQL, Redis и создание БД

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

Продолжайте после ответа PostgreSQL `accepting connections` и Redis `PONG`; во время начальной инициализации повторите проверки готовности.

`POSTGRES_DB=cashapp` создаёт БД при первом запуске нового контейнера. Если контейнеры уже созданы, запустите их командой `docker start cashcraft-postgres cashcraft-redis` вместо повторного `docker run`.

## Окружение и миграции Goose

Задайте эти переменные в каждом терминале, где запускаете Ledger или Gateway:

```bash
export DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
export REDIS_ADDR='localhost:6379'
export REDIS_DB='0'
export REDIS_PASSWORD=''
```

`DATABASE_URL` имеет приоритет над `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASS`, `DB_NAME`. Значения по умолчанию: `localhost:5432`, `postgres/postgres`, БД `cashapp`, `sslmode=disable`. Redis по умолчанию использует `localhost:6379`, БД `0`, без пароля. `.env` автоматически не читается.

Установите Goose и примените миграции **до** первого запуска сервиса и после изменения схемы:

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.29.0
export PATH="$(go env GOPATH)/bin:$PATH"
for migration_file in ledger/migrations/*.sql; do
  goose -dir "$migration_file" validate
done
goose -dir ledger/migrations postgres "$DATABASE_URL" up
goose -dir ledger/migrations postgres "$DATABASE_URL" status
```

Для `validate` передаются только SQL-файлы: рядом находится служебный `embed.go`, который Goose 3.29.0 при проверке всего каталога ошибочно рассматривает как Go-миграцию. Команды `up` и `status` используют каталог как прежде.

Откат последней миграции:

```bash
goose -dir ledger/migrations postgres "$DATABASE_URL" down
```

Первый `down` удаляет таблицу `expenses`, второй — `budgets`. Откат удаляет данные соответствующей таблицы.

## Запуск Ledger

После подготовки из `financial-planner`:

```bash
cd ledger
go run ./cmd/ledger
```

При старте выполняются `sql.Open("pgx", dsn)`, настройка пула (10 открытых, 5 простаивающих соединений, срок жизни 30 минут), `PingContext` и Redis `PING`. Успех виден по сообщениям `Redis connected: ...` (если Redis доступен) и `Ledger service initialized`. CLI выводит сохранённые бюджеты и транзакции и завершает работу. HTTP-сервер запускается отдельно в Gateway.

Данные сохраняются между запусками. Период бюджета не хранится в текущей SQL-схеме, поэтому поле `period` в HTTP-ответе остаётся пустой строкой.

## Проверка через Gateway и cURL

В другом терминале повторите экспорт переменных выше и запустите из `financial-planner`:

```bash
cd gateway
go run .
```

Выполняйте примеры на новой мигрированной БД:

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

Дважды запросите отчёт подряд:

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Оба запроса возвращают `200` и `[{"category":"еда","total":450}]`. Если готового ключа ещё нет, в терминале Gateway первый запрос логируется как `report summary cache miss`, второй — как `report summary cache hit`. Ключ `report:summary:2025-09-01:2025-09-30` содержит JSON с TTL 30 секунд. Срок жизни можно посмотреть отдельно:

```bash
docker exec cashcraft-redis redis-cli TTL report:summary:2025-09-01:2025-09-30
```

После истечения TTL следующий запрос пересчитывает отчёт через SQL. Обе границы диапазона включены. После добавления расходов старый отчёт может сохраняться до истечения TTL. При недоступном Redis используется PostgreSQL.

## Тесты

Из каталога `financial-planner/ledger`:

```bash
export TEST_DATABASE_URL="$DATABASE_URL"
go test -race -shuffle=on ./...
```

Интеграционные тесты создают и удаляют отдельные схемы; роли нужно право `CREATE SCHEMA`. Без `TEST_DATABASE_URL` SQL-сценарии пропускаются. Кеш проверяется через miniredis, включая TTL без ожидания таймера.

Тесты `internal/repository/pg` проверяют UPSERT, поиск отсутствующего бюджета, порядок списков, обработку `NULL`, округление `NUMERIC`, суммы по категориям, совместную работу репозиториев внутри SQL-транзакции и откат, а также ошибки SQL. Проверки отменённого контекста выполняются без PostgreSQL.

Unit-тесты `internal/service` используют подставные репозитории и `UnitOfWork`, без PostgreSQL и Redis. Они проверяют валидацию до доступа к данным, правило бюджета и десятичную границу лимита, отсутствие бюджета, выбор репозиториев текущей транзакции, ошибки хранилища и commit, а также отмену контекста. SQL-сценарии commit/rollback `UnitOfWork` используют `TEST_DATABASE_URL`.

Тесты фабрики проверяют ошибки DSN, отмену и истечение контекста, передачу контекста в Ping, отсутствие запросов миграций, закрытие ресурсов, независимость от глобальных подключений и работу без Redis. Проверки жизненного цикла используют тестовый SQL-коннектор и miniredis, поэтому не требуют PostgreSQL. HTTP-интеграционные тесты создают сервис настоящей фабрикой после применения миграций в отдельную тестовую схему.

Unit-тесты `ReportService` используют только подставные контракты: проверяют валидацию до доступа к данным, попадание в кеш, чтение репозитория при промахе или ошибке кеша, TTL, пустые отчёты и распространение ошибок репозитория. Существующие SQL/HTTP-интеграционные тесты продолжают проверять тот же публичный API.
