# Фича-флаги

Фича-флаги задаются переменными окружения в секции `Feature` конфига backend (`back/internal/application/config.go`). Все выключены по умолчанию, кроме `FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED`.

| Переменная                              | Описание                                                                                                                   | По умолчанию |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | ------------ |
| `FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED`    | Автоматические обезличенные аккаунты (несовместим с `FEATURE_AUTH_SSO_ENABLED`)                                            | `true`       |
| `FEATURE_AUTH_EMAIL_ENABLED`            | Вход и регистрация по email-коду (отправка кода, верификация, активация)                                                   | `false`      |
| `FEATURE_AUTH_SSO_ENABLED`              | Вход через SSO по протоколу OIDC (несовместим с `FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED`)                                      | `false`      |
| `FEATURE_AUTH_SSO_ISSUER_URL`           | Issuer URL OIDC-провайдера для discovery (обязателен при включённом SSO)                                                   | (пусто)      |
| `FEATURE_AUTH_SSO_CLIENT_ID`            | Идентификатор клиента у OIDC-провайдера (обязателен при включённом SSO)                                                    | (пусто)      |
| `FEATURE_AUTH_SSO_CLIENT_SECRET`        | Секрет клиента у OIDC-провайдера (обязателен при включённом SSO)                                                           | (пусто)      |
| `FEATURE_AUTH_SSO_REDIRECT_URL`         | URL callback бэкенда для возврата от провайдера (обязателен при включённом SSO)                                            | (пусто)      |
| `FEATURE_CAPTCHA_ENABLED`               | Включить проверку капчи                                                                                                    | `false`      |
| `FEATURE_CAPTCHA_PROVIDER`              | Провайдер капчи (`yandex`)                                                                                                 | `yandex`     |
| `FEATURE_CAPTCHA_YANDEX_SERVER_KEY`     | Серверный ключ капчи Yandex (обязателен при включённой капче)                                                              | (пусто)      |
| `FEATURE_CAPTCHA_YANDEX_SITE_KEY`       | Публичный ключ сайта капчи Yandex (обязателен при включённой капче, отдаётся фронтенду через API)                          | (пусто)      |
| `FEATURE_DEV_LOGIN_ENABLED`             | Вход без email-кода для указанных пользователей (только при `environment=local`)                                           | `false`      |
| `FEATURE_DEV_LOGIN_EMAILS`              | Белый список email существующих пользователей для входа без кода, например `user1@example.com,user2@example.com`           | (пусто)      |
| `FEATURE_IP_MASKING_ENABLED`            | Маскировка IP-адресов при записи в сохраняемые места (`privacy_log`, логи WebSocket, атрибуты трейсера)                    | `false`      |
| `FEATURE_IP_MASKING_V4_OCTETS`          | Количество сохраняемых октетов IPv4 (1..4)                                                                                 | `3`          |
| `FEATURE_IP_MASKING_V6_OCTETS`          | Количество сохраняемых групп IPv6 (1..8)                                                                                   | `7`          |
| `FEATURE_ALLOWED_EMAIL_DOMAINS_ENABLED` | Ограничение регистрации по суффиксам доменов почты (список в `FEATURE_ALLOWED_EMAIL_DOMAINS_LIST`, суффиксы через запятую) | `false`      |
| `FEATURE_ALLOWED_EMAIL_DOMAINS_LIST`    | Разрешённые суффиксы доменов для регистрации, например `example.com,corp.example.com`                                      | (пусто)      |
| `FEATURE_WS_FANOUT_ENABLED`             | WebSocket-событий через Redis pub/sub. Нужен только при запуске нескольких реплик, см. [6-replicas.md](../administration/replicas.md)      | `false`      |
| `FEATURE_MCP_ENABLED`                   | Включить MCP-сервер на `/api/mcp`                                                                                          | `false`      |
| `FEATURE_MCP_MAX_BODY_BYTES`            | Максимальный размер тела запроса к MCP-серверу в байтах                                                                    | `1048576`    |

## Проверки при старте

Невалидные комбинации блокируют старт приложения с ошибкой:

- `FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED=true` вместе с `FEATURE_AUTH_SSO_ENABLED=true`.
- Одновременно выключены `FEATURE_AUTH_EMAIL_ENABLED`, `FEATURE_AUTH_SSO_ENABLED` и `FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED`.
- При включённом SSO `APP_BASE_URL` должен быть валидным http/https URL без trailing slash — на него ведёт `302` после успешного SSO-callback.
- Переменные `MAILER_*` обязательны при `FEATURE_AUTH_EMAIL_ENABLED=true`.
- При включённой капче обязательны `FEATURE_CAPTCHA_YANDEX_SERVER_KEY` и `FEATURE_CAPTCHA_YANDEX_SITE_KEY`.
- При включённом ограничении доменов обязателен непустой `FEATURE_ALLOWED_EMAIL_DOMAINS_LIST`.
- При включённом `FEATURE_DEV_LOGIN_ENABLED` обязателен непустой `FEATURE_DEV_LOGIN_EMAILS`; сам эндпоинт входа без кода работает только при `environment=local`, а логиниться можно только под email из списка.
- При включённом WS_FANOUT обязателен доступный Redis (`REDIS_ADDR`); недоступность Redis на старте не роняет приложение — realtime-события деградируют с warn в логе.
- `FEATURE_MCP_MAX_BODY_BYTES` должен быть положительным.
