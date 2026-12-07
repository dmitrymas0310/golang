# Gateway

Gateway обслуживает HTTP и вызывает Auth/Ledger по gRPC. Его Go-модуль не импортирует бизнес-модули или SQL-драйверы. [Полная инструкция и cURL](../../README.md).

`POST /auth/register` и `POST /auth/login` возвращают JWT. Все `/api/*` защищены Bearer-проверкой: HS256, подпись, issuer, audience, обязательный срок действия и subject. Токен передаётся Ledger через gRPC metadata вместе с контекстом запроса; Ledger проверяет его повторно. Без настройки авторизации обработчики отказывают в доступе.

Публичны `/ping`, `/ready`, `/openapi.json`, `/auth/register`, `/auth/login`. `/ready` проверяет оба gRPC-сервиса и доступность БД. При старте обязательны `JWT_SECRET`, `LEDGER_ADDR`, `AUTH_ADDR` (адреса имеют локальные значения по умолчанию). HTTP_PORT=8080, REQUEST_TIMEOUT=2s; подробная таблица env — в корневом README.

API сохраняет бюджеты, транзакции, summary и bulk. Добавлены `/api/reports/details`, `/api/transactions/import.csv` и `/api/transactions/export.csv`. CSV-ответ проходит middleware с Content-Type text/csv; ошибки остаются JSON. OpenAPI встроен в бинарь из `internal/api/openapi.json`.

Тесты проверяют DTO, JWT, отсутствие вызова Ledger без токена, передачу metadata/context, статусы, отмену RPC, readiness и завершение HTTP. Из корня: `make test`, `make coverage`; SQL-тесты находятся в Ledger. Сквозная проверка: `API_URL=http://localhost:8080 python3 scripts/smoke.py` на запущенном стенде.
