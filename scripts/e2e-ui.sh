#!/usr/bin/env bash

# Запуск UI-стенда (браузерские E2E-сценарии, front/e2e/). Если dev-стенд
# (make dev) не запущен — поднимает его сам. Аргумент — имя сценария или all (по умолчанию):
# все сценарии из front/e2e/scenarios/ по очереди.
#
# Конфиг стенда прогон не берёт из чужих файлов (back/.envrc, front/.env.*):
# - работающий стенд — фактический конфиг из .run/stand.env (пишет scripts/dev.sh);
# - стенд не запущен, back/.envrc есть — поднимает как make dev и читает .run/stand.env;
# - стенд не запущен, back/.envrc нет (CI) — выставляет свой конфиг back и front,
#   создаёт контейнер БД и поднимает стенд.
# Всё, что прогон выставил, на выходе восстанавливается: переменные, заданные
# до запуска, имеют приоритет и возвращаются как были.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# Неинтерактивные оболочки могут не загружать профиль пользователя: добавляем
# типовые каталоги bun, как это делает scripts/dev.sh.
for dir in "$HOME/.local/bin" "$HOME/.bun/bin"; do
	if [[ -d "$dir" && ":$PATH:" != *":$dir:"* ]]; then
		export PATH="$dir:$PATH"
	fi
done

SCENARIOS_DIR="$ROOT/front/e2e/scenarios"
TARGET="${1:-all}"
STAND_ENV_FILE="$ROOT/.run/stand.env"
DB_CONTAINER="klubok-postgres"

# Переменные, которыми управляет прогон.
MANAGED_VARS=(
	E2E_UI_API_BASE E2E_UI_APP_BASE E2E_UI_WS_BASE E2E_UI_DB_CONTAINER
	E2E_UI_DB_USER E2E_UI_DB_NAME E2E_UI_COOKIE_NAME E2E_UI_CHROMIUM
	ENVIRONMENT LOG_LEVEL APP_BASE_URL HTTP_PORT HTTP_CORS_ALLOW_ORIGINS
	HTTP_RATE_LIMIT_BY_IP WEBSOCKET_PORT COOKIE_SECURE COOKIE_DOMAIN
	POSTGRES_HOST POSTGRES_PORT POSTGRES_USER POSTGRES_PASSWORD POSTGRES_DB
	GOOSE_DRIVER GOOSE_DBSTRING GOOSE_MIGRATION_DIR STORAGE_PROVIDER
	STORAGE_LOCAL_PATH FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED
	FEATURE_AUTH_EMAIL_ENABLED MAILER_HOST MAILER_PORT MAILER_USERNAME
	MAILER_PASSWORD MAILER_FROM VITE_API_BASE_URL VITE_WEBSOCKET_BASE_URL
)
declare -A SAVED_ENV=()

# --- вывод -------------------------------------------------------------

if [[ -t 1 ]]; then
	C_GREEN=$'\033[32m'; C_BLUE=$'\033[34m'; C_RESET=$'\033[0m'
else
	C_GREEN=""; C_BLUE=""; C_RESET=""
fi

info() { printf '%s\n' "${C_BLUE}==>${C_RESET} $*"; }
ok()   { printf '%s\n' "${C_GREEN}  ✓${C_RESET} $*"; }

# --- окружение стенда --------------------------------------------------

save_env() {
	local name
	for name in "${MANAGED_VARS[@]}"; do
		if [[ -v $name ]]; then
			SAVED_ENV[$name]=${!name}
		fi
	done
}

restore_env() {
	local name
	for name in "${MANAGED_VARS[@]}"; do
		if [[ -v "SAVED_ENV[$name]" ]]; then
			export "$name=${SAVED_ENV[$name]}"
		else
			unset "$name"
		fi
	done
}

# stand_defaults — конфиг back, когда back/.envrc нет: минимум, нужный стенду.
# Фикстуры вставляются в БД напрямую, почта и dev-логин не нужны.
stand_defaults() {
	cat <<EOF
ENVIRONMENT=local
LOG_LEVEL=debug
APP_BASE_URL=http://localhost:5173
HTTP_PORT=5172
HTTP_CORS_ALLOW_ORIGINS=http://localhost:5173
HTTP_RATE_LIMIT_BY_IP=1000
WEBSOCKET_PORT=5171
FEATURE_FAKE_AUTO_ACCOUNTS_ENABLED=false
FEATURE_AUTH_EMAIL_ENABLED=true
MAILER_HOST=smtp.example.com
MAILER_PORT=465
MAILER_USERNAME=no-reply@domain.tld
MAILER_PASSWORD=password
MAILER_FROM=Клубок <no-reply@domain.tld>
COOKIE_SECURE=false
COOKIE_DOMAIN=localhost
POSTGRES_HOST=127.0.0.1
POSTGRES_PORT=5432
POSTGRES_USER=postgres
POSTGRES_PASSWORD=postgres
POSTGRES_DB=postgres
GOOSE_DRIVER=postgres
GOOSE_MIGRATION_DIR=./migrations
STORAGE_PROVIDER=local
STORAGE_LOCAL_PATH=./storage
EOF
}

# Выставляет переменные из stdin (KEY=VALUE), только не заданные до запуска.
apply_env() {
	local line
	while IFS= read -r line; do
		[[ -n "$line" ]] || continue
		if [[ ! -v "${line%%=*}" ]]; then
			# shellcheck disable=SC2163
			export "$line"
		fi
	done
}

# Конфиг стенда из .run/stand.env. Переменные, заданные до запуска, не трогает.
load_stand_env() {
	[[ -f "$STAND_ENV_FILE" ]] || { echo "❌ Нет $STAND_ENV_FILE — конфиг стенда не записан, смотри вывод make dev" >&2; exit 1; }
	apply_env <"$STAND_ENV_FILE"
}

# Работает ли стенд с конфигом из .run/stand.env.
stand_up() {
	(
		set -a
		# shellcheck disable=SC1090
		source "$STAND_ENV_FILE"
		curl -sf -o /dev/null --max-time 2 "$E2E_UI_APP_BASE/" &&
			curl -sf -o /dev/null --max-time 2 "$E2E_UI_API_BASE/health/live"
	)
}

ensure_db() {
	if docker inspect "$DB_CONTAINER" >/dev/null 2>&1; then
		return
	fi
	info "[e2e-ui] Контейнер $DB_CONTAINER не существует — создаю (postgres:17-alpine, порт $POSTGRES_PORT)"
	docker run --name "$DB_CONTAINER" \
		-e POSTGRES_PASSWORD="$POSTGRES_PASSWORD" \
		-e POSTGRES_DB="$POSTGRES_DB" \
		-e POSTGRES_USER="$POSTGRES_USER" \
		-p "$POSTGRES_PORT:5432" -d postgres:17-alpine
}

if ! command -v bun >/dev/null 2>&1; then
	echo "❌ bun не найден в PATH — установи bun (https://bun.sh)" >&2
	exit 1
fi

# Прогоны только последовательные: фикстуры стенда общие, параллельный прогон
# на одном стенде не поддерживается.
if [[ "$TARGET" == "all" ]]; then
	mapfile -t NAMES < <(basename -s .mjs "$SCENARIOS_DIR"/*.mjs | sort)
elif [[ -f "$SCENARIOS_DIR/$TARGET.mjs" ]]; then
	NAMES=("$TARGET")
else
	echo "❌ Сценарий не найден: $SCENARIOS_DIR/$TARGET.mjs" >&2
	echo "   Доступные сценарии:" >&2
	ls "$SCENARIOS_DIR"/*.mjs 2>/dev/null | xargs -n1 basename | sed 's/\.mjs$//' | sed 's/^/   - /' >&2
	exit 1
fi

# Стенд поднимаем сами: прогон всегда начинается с работающего стенда, даже
# если его никто не запустил заранее (make dev идемпотентен — уже работающие
# компоненты не перезапускаются).
save_env
trap restore_env EXIT

if [[ -f "$STAND_ENV_FILE" ]] && stand_up; then
	load_stand_env
	ok "[e2e-ui] Dev-стенд уже запущен (${E2E_UI_APP_BASE}, конфиг из .run/stand.env)"
else
	info "[e2e-ui] Dev-стенд не запущен — запускаю (БД + back + front; первый запуск back компилируется долго)..."
	if [[ -f "$ROOT/back/.envrc" ]]; then
		# Настройки разработчика: стенд поднимается как make dev, прогон следует за ним.
		info "[e2e-ui] back/.envrc найден — стенд поднимается по нему"
	else
		info "[e2e-ui] back/.envrc нет — стенд поднимается с конфигом прогона"
		apply_env < <(stand_defaults)
		# Составные переменные зависят от уже разрешённых частей.
		GOOSE_DBSTRING="${GOOSE_DBSTRING:-host=${POSTGRES_HOST} port=${POSTGRES_PORT} user=${POSTGRES_USER} password=${POSTGRES_PASSWORD} dbname=${POSTGRES_DB} sslmode=disable}"
		# Vite берёт VITE_* из окружения раньше, чем из .env.*-файлов.
		VITE_API_BASE_URL="${VITE_API_BASE_URL:-http://localhost:${HTTP_PORT}/api}"
		VITE_WEBSOCKET_BASE_URL="${VITE_WEBSOCKET_BASE_URL:-ws://localhost:${WEBSOCKET_PORT}/ws}"
		export GOOSE_DBSTRING VITE_API_BASE_URL VITE_WEBSOCKET_BASE_URL
		ensure_db
	fi
	bash "$ROOT/scripts/dev.sh" start || { echo "❌ Не удалось запустить dev-стенд — смотри вывод выше и make dev-logs" >&2; exit 1; }
	load_stand_env
	ok "[e2e-ui] Dev-стенд запущен (${E2E_UI_APP_BASE})"
fi

cd "$ROOT/front"

# Упавший сценарий не останавливает остальные: итог печатается по всем.
FAILED=()
TOTAL=${#NAMES[@]}
info "[e2e-ui] Сценариев к запуску: $TOTAL (${NAMES[*]})"
for i in "${!NAMES[@]}"; do
	name="${NAMES[i]}"
	started=$SECONDS
	info "[e2e-ui] $((i + 1))/$TOTAL: $name"
	if bun "$SCENARIOS_DIR/$name.mjs"; then
		ok "[e2e-ui] $name ($((SECONDS - started))с)"
	else
		echo "    ✗ $name ($((SECONDS - started))с)" >&2
		FAILED+=("$name")
	fi
done

if (( TOTAL > 1 )); then
	echo
	info "[e2e-ui] Итог: прошедших $(( TOTAL - ${#FAILED[@]} )) из $TOTAL за ${SECONDS}с"
	(( ${#FAILED[@]} == 0 )) || printf '    ✗ %s\n' "${FAILED[@]}"
fi
(( ${#FAILED[@]} == 0 ))
