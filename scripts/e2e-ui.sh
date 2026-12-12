#!/usr/bin/env bash

# Запуск UI-стенда (браузерные E2E-сценарии, front/e2e/). Если dev-стенд
# (make dev) не запущен — поднимает его сам. Аргумент — имя сценария или all (по умолчанию):
# все сценарии из front/e2e/scenarios/ по очереди.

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

# --- вывод -------------------------------------------------------------

if [[ -t 1 ]]; then
	C_GREEN=$'\033[32m'; C_BLUE=$'\033[34m'; C_RESET=$'\033[0m'
else
	C_GREEN=""; C_BLUE=""; C_RESET=""
fi

info() { printf '%s\n' "${C_BLUE}==>${C_RESET} $*"; }
ok()   { printf '%s\n' "${C_GREEN}  ✓${C_RESET} $*"; }

stand_up() {
	curl -sf -o /dev/null --max-time 2 http://localhost:5173/ && curl -sf -o /dev/null --max-time 2 http://localhost:5172/api/health/live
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
if ! stand_up; then
	info "[e2e-ui] Dev-стенд не запущен — запускаю (БД + back + front; первый запуск back компилируется долго)..."
	bash "$ROOT/scripts/dev.sh" start || { echo "❌ Не удалось запустить dev-стенд — смотри вывод выше и make dev-logs" >&2; exit 1; }
fi
ok "[e2e-ui] Dev-стенд запущен"

cd "$ROOT/front"

# Упавший сценарий не останавливает остальные: итог печатается по всем.
FAILED=()
TOTAL=${#NAMES[@]}
info "[e2e-ui] Сценариев к запуску: $TOTAL (${NAMES[*]})"
for i in "${!NAMES[@]}"; do
	name="${NAMES[$i]}"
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
