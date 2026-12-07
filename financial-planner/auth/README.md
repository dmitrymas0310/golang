# Auth

Отдельный gRPC-процесс с методами Register/Login. `internal/domain` содержит пользователя и контракт Users; `repository/pg` хранит пользователей в auth_users; `service` валидирует email/пароль, создаёт bcrypt-хеши и JWT; `transport/grpc` преобразует ошибки в статусы.

Секрет JWT_SECRET обязателен и должен совпадать с секретом Gateway/Ledger. DATABASE_URL задаёт подключение PostgreSQL, AUTH_GRPC_PORT=50052, JWT_TTL=1h, STARTUP_TIMEOUT=5s, SHUTDOWN_TIMEOUT=5s. Схему создаёт общая миграция 00003 в `ledger/migrations`, приложения миграции не запускают. Стандартный gRPC Health Check проверяет чтение auth_users. При сигнале процесс завершает RPC, останавливает сервер и закрывает пул БД.

HTTP-вход находится только в Gateway: `/auth/register` и `/auth/login`. Пароли и JWT в логи не выводятся. Подробные [команды запуска и cURL](../../README.md).

Из корня: `make build`, `make test`, `make coverage`, `make proto`. Тесты сервиса проверяют хеширование, регистрацию/дубликаты, нормализацию email, вход, ошибки и отмену; реальное соединение Auth→PostgreSQL проверяется сквозным `scripts/smoke.py` на Compose-стенде.
