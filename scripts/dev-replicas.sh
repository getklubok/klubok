#!/usr/bin/env bash

# Локальный стенд двух реплик для проверки WS-фанаута.
# Дополняет dev.sh: рядом с обычным dev-стеком (make dev: БД + back1 + front1)
# поднимает redis, back2 и front2; каждый фронт смотрит на свой бэк,
# обе реплики работают с включённым фанаутом через Redis.
#
# Команды:
#   start   — redis-контейнер + перезапуск ОБОИХ бэков с включённым фанаутом
#   stop    — остановить поднятые скриптом процессы и вернуть back1 под управление dev.sh
#   status  — показать состояние стенда
#   logs [-f] [back1|back2|front2|redis]
#
# Порты: back1 — из back/.envrc (HTTP 5172, WS 5171, front1 5173),
#        back2 — HTTP 5182, WS 5181, metrics 6061, front2 5183, redis 6390.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN_DIR="$ROOT/.run"
LOG_DIR="$RUN_DIR/logs"
BACK1_PGID_FILE="$RUN_DIR/back1.pgid"    # back1, запущенный этим скриптом (режим redis)
BACK2_PGID_FILE="$RUN_DIR/back2.pgid"
FRONT2_PGID_FILE="$RUN_DIR/front2.pgid"
DEV_BACK_PGID_FILE="$RUN_DIR/back.pgid"  # back1 под управлением dev.sh
LOCK_FILE="$RUN_DIR/dev-replicas.lock"

BACK_TIMEOUT=180
FRONT_TIMEOUT=60
REDIS_TIMEOUT=30

HTTP_PORT_2=5182
WS_PORT_2=5181
METRICS_PORT_2=6061
FRONT_PORT_2=5183

REDIS_CONTAINER="klubok-dev-redis"
REDIS_PORT=6390
REDIS_PASSWORD="klubok-dev"

# --- вывод -------------------------------------------------------------

if [[ -t 1 ]]; then
	C_GREEN=$'\033[32m'; C_YELLOW=$'\033[33m'; C_RED=$'\033[31m'; C_BLUE=$'\033[34m'; C_RESET=$'\033[0m'
else
	C_GREEN=""; C_YELLOW=""; C_RED=""; C_BLUE=""; C_RESET=""
fi

info() { printf '%s\n' "${C_BLUE}==>${C_RESET} $*"; }
ok()   { printf '%s\n' "${C_GREEN}  ✓${C_RESET} $*"; }
warn() { printf '%s\n' "${C_YELLOW}  !${C_RESET} $*"; }
err()  { printf '%s\n' "${C_RED}  ✗${C_RESET} $*" >&2; }
die()  { err "$*"; exit 1; }

usage() {
	cat <<'EOF'
Локальный стенд двух реплик Klubok (WS-фанаут через Redis).

Использование: bash scripts/dev-replicas.sh <команда> [аргументы]

Команды:
  start   redis + перезапуск обоих бэков с фанаутом (нужен работающий make dev)
  stop    остановить поднятые скриптом процессы, вернуть back1 под dev.sh
  status  состояние стенда
  logs [-f] [back1|back2|front2|redis]

Из корня проекта: make dev-replicas, make dev-replicas-stop,
make dev-replicas-status, make dev-replicas-logs ARGS="-f back2"
EOF
}

# --- окружение ---------------------------------------------------------

ensure_user_path() {
	local dir
	for dir in "$HOME/.local/bin" "$HOME/.bun/bin"; do
		if [[ -d "$dir" && ":$PATH:" != *":$dir:"* ]]; then
			export PATH="$dir:$PATH"
		fi
	done
}

# Загружает back/.envrc; переменные, выставленные после вызова, перекрывают его.
load_envrc() {
	if [[ ! -f "$ROOT/back/.envrc" ]]; then
		die "Нет файла back/.envrc — скопируй его из back/.envrc.example"
	fi

	set -a
	# shellcheck disable=SC1091
	source "$ROOT/back/.envrc"
	set +a

	HTTP_PORT="${HTTP_PORT:-5172}"
}

# env_back2 добавляет поверх .envrc порты второй реплики и включает фанаут.
env_back2() {
	export HTTP_PORT="$HTTP_PORT_2"
	export WEBSOCKET_PORT="$WS_PORT_2"
	export METRICS_PORT="$METRICS_PORT_2"
	export HTTP_CORS_ALLOW_ORIGINS="http://localhost:$FRONT_PORT_2"

	export FEATURE_WS_FANOUT_ENABLED=true
	export REDIS_ADDR="127.0.0.1:$REDIS_PORT"
	export REDIS_PASSWORD="$REDIS_PASSWORD"
}

# env_back1_redis включает фанаут на первой реплике (порты не трогаем).
env_back1_redis() {
	export FEATURE_WS_FANOUT_ENABLED=true
	export REDIS_ADDR="127.0.0.1:$REDIS_PORT"
	export REDIS_PASSWORD="$REDIS_PASSWORD"
}

# --- helpers -----------------------------------------------------------

http_ok() {
	curl -fs -o /dev/null --max-time 2 "$1"
}

port_busy() {
	timeout 1 bash -c "exec 3<>/dev/tcp/127.0.0.1/$1" 2>/dev/null
}

pgid_alive() {
	local file="$1" pgid
	[[ -f "$file" ]] || return 1
	pgid="$(cat "$file")"
	[[ "$pgid" =~ ^[0-9]+$ ]] || return 1
	kill -0 -- "-$pgid" 2>/dev/null
}

drop_pgid_if_stale() {
	local file="$1"
	if [[ -f "$file" ]] && ! pgid_alive "$file"; then
		rm -f "$file"
	fi
}

launch_detached() {
	local dir="$1" pgid_file="$2" log_file="$3"
	shift 3
	: >"$log_file"
	( cd "$dir" && exec setsid "$@" </dev/null >>"$log_file" 2>&1 ) 9>&- &
	local pid=$!
	echo "$pid" >"$pgid_file"
	# Группа процессов появляется только после setsid в потомке: до этого kill по -pid
	# отвечает ESRCH, и wait_ready на нагруженной машине принимает живой процесс за
	# упавший. Ждём появления группы (если потомок умер, это покажет сам wait_ready).
	local attempt
	for attempt in {1..100}; do
		pgid_alive "$pgid_file" && return 0
		kill -0 "$pid" 2>/dev/null || return 0
		sleep 0.1
	done
}

wait_ready() {
	local name="$1" url="$2" pgid_file="$3" log_file="$4" timeout="$5"
	local waited=0
	until http_ok "$url"; do
		if ! pgid_alive "$pgid_file"; then
			err "$name: процесс завершился с ошибкой, последние строки лога:"
			tail -n 40 "$log_file" >&2 || true
			exit 1
		fi
		(( waited < timeout )) || {
			err "$name: не дождался готовности за ${timeout}с, последние строки лога:"
			tail -n 40 "$log_file" >&2 || true
			exit 1
		}
		sleep 2
		waited=$((waited + 2))
	done
}

stop_pgid() {
	local name="$1" pgid_file="$2"
	drop_pgid_if_stale "$pgid_file"
	if ! pgid_alive "$pgid_file"; then
		return 0
	fi

	local pgid
	pgid="$(cat "$pgid_file")"
	info "$name: останавливаю (pgid $pgid, SIGTERM)..."
	kill -TERM -- "-$pgid" 2>/dev/null || true

	local waited=0
	while pgid_alive "$pgid_file" && (( waited < 15 )); do
		sleep 1
		waited=$((waited + 1))
	done
	if pgid_alive "$pgid_file"; then
		warn "$name: не завершился за 15с — отправляю SIGKILL"
		kill -KILL -- "-$pgid" 2>/dev/null || true
		sleep 1
	fi
	rm -f "$pgid_file"
	ok "$name: остановлен"
}

db_running() {
	[[ "$(docker inspect -f '{{.State.Running}}' klubok-postgres 2>/dev/null || true)" == "true" ]]
}

# --- redis -------------------------------------------------------------

redis_running() {
	[[ "$(docker inspect -f '{{.State.Running}}' "$REDIS_CONTAINER" 2>/dev/null || true)" == "true" ]]
}

redis_ready() {
	docker exec -e REDISCLI_AUTH="$REDIS_PASSWORD" "$REDIS_CONTAINER" redis-cli ping >/dev/null 2>&1
}

start_redis() {
	if redis_running; then
		ok "redis: контейнер $REDIS_CONTAINER уже запущен"
	else
		info "redis: запускаю контейнер $REDIS_CONTAINER (порт $REDIS_PORT)"
		docker rm "$REDIS_CONTAINER" >/dev/null 2>&1 || true
		docker run -d --name "$REDIS_CONTAINER" \
			-p "127.0.0.1:$REDIS_PORT:6379" \
			"redis:8-alpine" \
			redis-server --requirepass "$REDIS_PASSWORD" >/dev/null
	fi

	local waited=0
	until redis_ready; do
		(( waited < REDIS_TIMEOUT )) || die "redis: не готов за ${REDIS_TIMEOUT}с — смотри docker logs $REDIS_CONTAINER"
		sleep 1
		waited=$((waited + 1))
	done
	ok "redis: готов (порт $REDIS_PORT)"
}

stop_redis() {
	if redis_running; then
		info "redis: останавливаю контейнер..."
		docker stop "$REDIS_CONTAINER" >/dev/null
		docker rm "$REDIS_CONTAINER" >/dev/null
		ok "redis: контейнер удалён"
	else
		info "redis: не запущен"
	fi
}

# --- команды -----------------------------------------------------------

# start_back2 поднимает вторую реплику с включённым фанаутом.
start_back2() {
	load_envrc
	env_back2

	drop_pgid_if_stale "$BACK2_PGID_FILE"
	# Всегда перезапускаем: окружение могло измениться между командами.
	drop_pgid_if_stale "$BACK2_PGID_FILE"
	if pgid_alive "$BACK2_PGID_FILE"; then
		stop_pgid "back2" "$BACK2_PGID_FILE"
	fi

	if port_busy "$HTTP_PORT_2" || port_busy "$WS_PORT_2" || port_busy "$METRICS_PORT_2"; then
		die "back2: порт $HTTP_PORT_2/$WS_PORT_2/$METRICS_PORT_2 занят посторонним процессом — освободи порт вручную"
	fi

	info "back2: запускаю (make run, лог: $LOG_DIR/back2.log)"
	launch_detached "$ROOT/back" "$BACK2_PGID_FILE" "$LOG_DIR/back2.log" make run

	wait_ready "back2" "http://localhost:$HTTP_PORT_2/api/health/live" "$BACK2_PGID_FILE" "$LOG_DIR/back2.log" "$BACK_TIMEOUT"
	ok "back2: запущен (HTTP $HTTP_PORT_2, WS $WS_PORT_2, фанаут: on)"
}

start_front2() {
	drop_pgid_if_stale "$FRONT2_PGID_FILE"
	if pgid_alive "$FRONT2_PGID_FILE"; then
		info "front2: уже запущен (pgid $(cat "$FRONT2_PGID_FILE"))"
	elif port_busy "$FRONT_PORT_2"; then
		die "front2: порт $FRONT_PORT_2 занят посторонним процессом — освободи порт вручную"
	else
		info "front2: запускаю (лог: $LOG_DIR/front2.log)"
		export VITE_API_BASE_URL="http://localhost:$HTTP_PORT_2/api"
		export VITE_WEBSOCKET_BASE_URL="ws://localhost:$WS_PORT_2/ws"
		launch_detached "$ROOT/front" "$FRONT2_PGID_FILE" "$LOG_DIR/front2.log" \
			bunx vite dev --port "$FRONT_PORT_2" --strictPort
	fi

	wait_ready "front2" "http://localhost:$FRONT_PORT_2/" "$FRONT2_PGID_FILE" "$LOG_DIR/front2.log" "$FRONT_TIMEOUT"
	ok "front2: запущен (http://localhost:$FRONT_PORT_2)"
}

# start_back1_ours перезапускает первую реплику под управлением этого скрипта.
start_back1_ours() {
	# back1 под dev.sh — останавливаем и переходим на собственный pgid.
	drop_pgid_if_stale "$DEV_BACK_PGID_FILE"
	if pgid_alive "$DEV_BACK_PGID_FILE"; then
		info "back1: перезапускаю с фанаутом (был под dev.sh)"
		bash "$ROOT/scripts/dev.sh" stop back >/dev/null
	fi

	load_envrc
	env_back1_redis

	drop_pgid_if_stale "$BACK1_PGID_FILE"
	if pgid_alive "$BACK1_PGID_FILE"; then
		info "back1: уже запущен этим скриптом, перезапускаю с новым окружением"
		stop_pgid "back1" "$BACK1_PGID_FILE"
	fi

	if port_busy "$HTTP_PORT" || port_busy "${WEBSOCKET_PORT:-5171}"; then
		die "back1: порт $HTTP_PORT занят посторонним процессом — освободи порт вручную"
	fi

	info "back1: запускаю (make run, лог: $LOG_DIR/back1.log, фанаут: on)"
	launch_detached "$ROOT/back" "$BACK1_PGID_FILE" "$LOG_DIR/back1.log" make run

	wait_ready "back1" "http://localhost:$HTTP_PORT/api/health/live" "$BACK1_PGID_FILE" "$LOG_DIR/back1.log" "$BACK_TIMEOUT"
	ok "back1: запущен (HTTP $HTTP_PORT, фанаут: on)"
}

cmd_start() {
	db_running || die "БД не запущена — сначала выполни make dev"
	info "Стенд двух реплик: обе реплики запускаются с FEATURE_WS_FANOUT_ENABLED=true"

	start_redis
	start_back1_ours
	start_back2

	# front2 мог не быть поднят (например, стенд пересобран с нуля).
	start_front2

	printf '\n'
	ok "Стенд готов (фанаут включён):"
	printf '   Реплика 1 (front1→back1):  http://localhost:5173\n'
	printf '   Реплика 2 (front2→back2):  http://localhost:%s\n' "$FRONT_PORT_2"
	printf '   Открой окна в разных сессиях: обычное окно и инкогнито.\n'
}

cmd_stop() {
	stop_pgid "back2" "$BACK2_PGID_FILE"
	stop_pgid "front2" "$FRONT2_PGID_FILE"
	stop_pgid "back1" "$BACK1_PGID_FILE"

	# Если back1 был под этим скриптом — вернуть его под управление dev.sh.
	drop_pgid_if_stale "$DEV_BACK_PGID_FILE"
	if ! pgid_alive "$DEV_BACK_PGID_FILE" && db_running; then
		info "back1: возвращаю под управление dev.sh"
		bash "$ROOT/scripts/dev.sh" start back >/dev/null || warn "back1: не удалось запустить через dev.sh — выполни make dev restart back"
	fi

	stop_redis
	ok "Стенд остановлен"
}

cmd_status() {
	local code=0

	if db_running; then
		ok "БД:    запущена"
	else
		warn "БД:    не запущена (нужен make dev)"; code=1
	fi

	if pgid_alive "$DEV_BACK_PGID_FILE"; then
		ok "back1: запущен под dev.sh"
	elif pgid_alive "$BACK1_PGID_FILE"; then
		ok "back1: запущен этим скриптом (фанаут on)"
	else
		warn "back1: не запущен"; code=1
	fi

	drop_pgid_if_stale "$BACK2_PGID_FILE"
	if pgid_alive "$BACK2_PGID_FILE"; then
		ok "back2: запущен (HTTP $HTTP_PORT_2, WS $WS_PORT_2)"
	else
		warn "back2: не запущен"; code=1
	fi

	drop_pgid_if_stale "$FRONT2_PGID_FILE"
	if pgid_alive "$FRONT2_PGID_FILE"; then
		ok "front2: запущен (http://localhost:$FRONT_PORT_2)"
	else
		warn "front2: не запущен"; code=1
	fi

	if redis_running; then
		ok "redis: запущен (порт $REDIS_PORT)"
	else
		warn "redis: не запущен"; code=1
	fi

	exit "$code"
}

cmd_logs() {
	local follow=0 target="back2" arg
	for arg in "$@"; do
		case "$arg" in
			-f|--follow) follow=1 ;;
			back1|back2|front2|redis) target="$arg" ;;
			*) die "Неизвестный аргумент logs: $arg (допустимо: back1|back2|front2|redis)" ;;
		esac
	done

	local log_file
	case "$target" in
		back1) log_file="$LOG_DIR/back1.log" ;;
		back2) log_file="$LOG_DIR/back2.log" ;;
		front2) log_file="$LOG_DIR/front2.log" ;;
		redis)
			docker logs "$REDIS_CONTAINER" 2>&1 | tail -n 200
			(( follow )) && docker logs -f "$REDIS_CONTAINER" 2>&1
			return 0
			;;
	esac

	[[ -f "$log_file" ]] || die "Лога ещё нет: $log_file (запусти start)"
	if (( follow )); then
		tail -n 200 -f "$log_file"
	else
		tail -n 200 "$log_file"
	fi
}

# --- точка входа -------------------------------------------------------

acquire_lock() {
	mkdir -p "$RUN_DIR" "$LOG_DIR"
	exec 9>"$LOCK_FILE"
	flock -n 9 || die "Другой экземпляр скрипта уже выполняет команду — подожди его завершения"
}

main() {
	ensure_user_path
	if (( $# < 1 )); then
		usage
		exit 1
	fi

	local cmd="$1"
	shift

	case "$cmd" in
		start|stop)
			acquire_lock
			"cmd_$cmd" "$@"
			;;
		status)
			mkdir -p "$RUN_DIR" "$LOG_DIR"
			cmd_status "$@"
			;;
		logs)
			cmd_logs "$@"
			;;
		help|-h|--help)
			usage
			;;
		*)
			usage >&2
			die "Неизвестная команда: $cmd"
			;;
	esac
}

main "$@"
