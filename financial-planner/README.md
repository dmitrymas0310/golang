# Financial Planner

[Запуск, API, конфигурация и проверки](../README.md).

```text
HTTP / Google Apps Script
          ↓
       Gateway ──gRPC── Auth ── PostgreSQL (auth_users)
          └──────gRPC── Ledger ── PostgreSQL (budgets, expenses)
                           └──── Redis (кеш бюджетов и отчётов)
```

- `gateway/internal/api`: HTTP DTO, JWT middleware, статусы, OpenAPI; `internal/authclient` и `internal/ledgerclient` владеют gRPC-соединениями.
- `auth/internal/domain`: пользователь и контракт репозитория; `repository/pg`: PostgreSQL; `service`: регистрация, bcrypt и выдача JWT; `transport/grpc`: адаптер.
- `ledger/internal/domain`: сущности, контракты и идентичность пользователя в context; `service`: бюджет, отчёты, CSV, worker-pool; `repository/pg`: SQL с фильтром user_id; `transport/grpc`: protobuf-адаптер.
- `proto/auth/v1` и `proto/ledger/v1` находятся в корне Git-репозитория. Сгенерированные пакеты локальны для модулей.

Gateway не импортирует Go-модули Auth/Ledger и не подключается к БД. Ledger повторно проверяет JWT, а user_id берёт из проверенного subject, не из HTTP DTO. Внутренние библиотечные вызовы без идентичности сохраняют прежнюю учебную область legacy; из сети она недоступна.

Make, Compose, `.env.example`, Apps Script и примеры находятся в корне репозитория. `make compose-up` запускает db + redis + auth + ledger + gateway после миграций.
