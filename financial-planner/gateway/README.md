# Gateway

Gateway — HTTP-вход в приложение и gRPC-клиент Ledger. Его Go-модуль не зависит от модуля Ledger, PostgreSQL и Redis. Все операции бюджетов, расходов, сводки и bulk вызывают локально сгенерированный `gateway/ledger/v1.LedgerServiceClient` с контекстом HTTP-запроса.

[Запуск, .env, Makefile, Compose и cURL](../../README.md).

На старте `LEDGER_ADDR` (по умолчанию `localhost:50051`) проверяется через gRPC Health API. В Compose передаётся `LEDGER_ADDR=ledger:<GRPC_PORT>`. HTTP слушает все интерфейсы на `<HTTP_PORT>` (по умолчанию 8080). `REQUEST_TIMEOUT=2s`, `STARTUP_TIMEOUT=5s`, `SHUTDOWN_TIMEOUT=5s`, `READINESS_TIMEOUT=500ms`, `READ_HEADER_TIMEOUT=5s`, `IDLE_TIMEOUT=60s`; значения меняются через env.

## HTTP-контракты

| Метод | Путь | Результат |
| --- | --- | --- |
| GET | `/ping` | `200`, `{"message":"pong"}` |
| GET | `/ready` | `200`, `{"status":"ready"}` при готовности Ledger/БД; иначе `503` |
| POST/GET | `/api/budgets` | `201` сохранённый бюджет / `200` список |
| POST/GET | `/api/transactions` | `201` созданный расход / `200` список |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | `200`, объект сумм по категориям |
| POST | `/api/transactions/bulk?workers=4` | `200`, `accepted`, `rejected`, `errors` |
| PUT | `/api/budgets` | `501`, прежняя заглушка |

DTO транзакции: `amount`, `category`, необязательное `description`, `date` в формате `YYYY-MM-DD`; ответ дополнительно содержит `id`. DTO бюджета: `category`, `limit`; ответ содержит также `period` (текущая БД его не сохраняет). Пустые списки — `[]`, пустой отчёт — `{}`.

Bulk принимает JSON-массив транзакций. `workers` — целое 1–32, по умолчанию 4. Импорт выполняется пулом Ledger через RPC `ImportTransactions`. Индексы ошибок с нуля; завершённый импорт, включая полный отказ, возвращает `200`:

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}
```

Неправильный JSON, несколько JSON-значений, `null` вместо массива/элемента и неверный `workers` возвращают `400` до RPC. Валидация сущностей и проверка бюджета находятся в Ledger. Отчёт принимает обязательные календарные `from`/`to`, включая обе границы; неверный диапазон даёт `400`.

## Ошибки и остановка

`InvalidArgument` → 400, `FailedPrecondition`/`Aborted` → 409, `DeadlineExceeded`/`Canceled` → 504, остальные → 500. Формат ошибок сохранён: `{"error":"…"}`. Подробности внутренних ошибок скрыты. Контекст middleware передаётся во все RPC; просроченные ответы отбрасываются. Частичная сводка отменённого импорта остаётся в Ledger и его логах, HTTP получает JSON-ошибку 504.

При `SIGINT`/`SIGTERM` HTTP-сервер перестаёт принимать запросы, ждёт завершения и закрывает gRPC-клиент. Healthcheck Compose обращается к `/ready`; `/ping` продолжает отвечать при недоступном Ledger.

## Разработка

Из корня: `make proto`, `make build`, `make test`. Из каталога Gateway: `go test -race ./...`. Тесты используют protobuf-клиентов и реальный gRPC-транспорт `bufconn`, проверяют все HTTP-маршруты, статусы, таймауты и отмену. SQL и бизнес-правила проверяются в модуле Ledger; сквозной стенд — через Compose.
