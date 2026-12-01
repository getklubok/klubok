# Локальный запуск

## Адреса по умолчанию

- [API](http://127.0.0.1:5172/api/)
- [Web](http://127.0.0.1:5173/)
- [Health Live](http://127.0.0.1:5172/api/health/live)
- [Health Ready](http://127.0.0.1:5172/api/health/ready)

## Быстрый запуск dev-серверов

Вместо ручного запуска в двух терминалах можно управлять всем из корня проекта (требуется выполненный `make init` в `back` и `front`):

- `make dev` — запускает БД, backend и frontend в правильном порядке и фоновом режиме (логи в `.run/logs/`), безопасно запускать повторно;
- `make dev-status` — статус серверов;
- `make dev-stop` — останавливает frontend, backend и контейнер PostgreSQL;
- `make dev-restart` — перезапуск; `make dev-logs ARGS="-f back"` — просмотр логов;
- выборочный таргет: `make dev ARGS=back`, `make dev ARGS=front`.

## Backend

Понадобятся Go 1.26.11 или новее и Docker.

1. Скопируйте `back/.envrc.example` в `back/.envrc`.
2. Откройте отдельный терминал и перейдите в каталог `back`.
3. Загрузите переменные окружения через [direnv](https://direnv.net) или выполните `source .envrc`.
4. Выполните `make init` — команда установит зависимости и инструменты, а также создаст контейнер PostgreSQL.
5. Выполните `make run` — команда применит миграции и запустит backend с race detector.

## Frontend

Понадобятся [bun](https://bun.sh) и запущенный backend.

1. Скопируйте `front/.env.development.example` в `front/.env.development`.
2. Откройте отдельный терминал и перейдите в каталог `front`.
3. Выполните `make init` — команда установит зависимости и сгенерирует API-клиент из OpenAPI.
4. Выполните `make run` — команда запустит Vite dev server.

## Вход без кода для локальной разработки

Чтобы входить под существующими пользователями без email-кода (например, чтобы одновременно тестировать нескольких участников), включите в `back/.envrc`:

```bash
export FEATURE_DEV_LOGIN_ENABLED=true
export FEATURE_DEV_LOGIN_EMAILS="user1@example.com,user2@example.com"
```

Работает только при `ENVIRONMENT=local`. После перезапуска backend в форме входа появится блок «Dev-вход без кода». Подробнее см. [фича-флаги](../2-administration/2-feature-flags.md).

## AI-ассистент

1. Инициализируйте CodeGraph:
    ```json
    codegraph init
    ```
2. Инициализируйте OpenSpec:
    ```bash
    openspec init --language "Russian (ru-RU)"
    ```
3. Для проверки UI в реальном браузере поставьте chromium для UI-стенда:
    ```bash
    cd front && make browser-install
    ```
    Дальше работают `make dev` (стенд) и `make e2e-ui ARGS=<сценарий>` из корня проекта — подробности в [UI-стенде](4-ui-stand.md).
