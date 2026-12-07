# Сервисы Gateway и Ledger

[Полный запуск, переменные окружения, Makefile и примеры API](../README.md).

```text
HTTP → Gateway → gRPC → Ledger → PostgreSQL
```

Gateway содержит только HTTP DTO, middleware и gRPC-клиент. Ledger — отдельный процесс, который собирает бизнес-сервис и репозитории и реализует `LedgerService`. Домен, сервис и SQL-репозитории сохранены без изменения бизнес-правил.

```text
proto/ledger/v1/ledger.proto       # контракт находится в корне Git-репозитория
financial-planner/
├── gateway/
│   ├── main.go                   # HTTP, gRPC-клиент, конфигурация и остановка
│   ├── internal/api/             # HTTP DTO, маршруты и маппинг ошибок
│   ├── internal/config/          # env: порты и таймауты
│   ├── internal/ledgerclient/    # подключение и gRPC readiness
│   └── ledger/v1/                # локальный сгенерированный пакет
└── ledger/
    ├── app.go, service.go        # фабрика и сборка зависимостей
    ├── internal/domain/         # модели, валидация, контракты
    ├── internal/service/        # бюджеты, расходы, отчёт и worker-pool
    ├── internal/repository/pg/  # PostgreSQL через Context API
    ├── internal/transport/grpc/ # серверные RPC и health
    ├── ledger/v1/               # локальный сгенерированный пакет
    ├── migrations/              # явные SQL-миграции Goose
    └── cmd/ledger/              # gRPC на GRPC_PORT (50051)
```

В Compose три сервиса: `db`, `ledger`, `gateway`. Gateway получает `LEDGER_ADDR`, Ledger — `DATABASE_URL`; внутри сети используются имена сервисов. `.env.example`, Makefile и Compose находятся в корне репозитория. Основной сценарий: `cp .env.example .env`, `make migrate-up`, `make compose-up`.

`/ping` проверяет HTTP-процесс; `/ready` вызывает gRPC Health API Ledger, который проверяет БД. `REQUEST_TIMEOUT` передаётся через HTTP → gRPC → SQL. Процессы останавливаются по `SIGINT`/`SIGTERM` и освобождают ресурсы.

Все HTTP-контракты бюджетов, расходов, отчёта и bulk сохранены. `ImportTransactions` вызывает прежний worker-pool в Ledger; Gateway только преобразует DTO и JSON. Статусы gRPC преобразуются в HTTP 400/409/504/500.

`make test` проверяет оба модуля. `TEST_DATABASE_URL` включает SQL-тесты Ledger с временными схемами; Gateway не импортирует Ledger даже в тестах. `make proto` генерирует по два файла в каждом локальном пакете без третьего Go-модуля.
