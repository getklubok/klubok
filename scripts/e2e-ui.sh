#!/usr/bin/env bash

# Запуск UI-стенда (браузерные E2E-сценарии, front/e2e/): требует работающего
# dev-стенда (make dev). Аргумент — имя сценария (по умолчанию realtime-echo)
# или all: все сценарии из front/e2e/scenarios/ по очереди.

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
TARGET="${1:-realtime-echo}"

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

if ! curl -sf -o /dev/null http://localhost:5173/ || ! curl -sf -o /dev/null http://localhost:5172/api/health/live; then
	echo "❌ Dev-стенд не запущен — сначала сделай make dev из корня проекта" >&2
	exit 1
fi

cd "$ROOT/front"

# Упавший сценарий не останавливает остальные: итог печатается по всем.
FAILED=()
for name in "${NAMES[@]}"; do
	echo "==> [e2e-ui] $name"
	if bun "$SCENARIOS_DIR/$name.mjs"; then
		echo "    ✓ $name"
	else
		echo "    ✗ $name"
		FAILED+=("$name")
	fi
done

if (( ${#NAMES[@]} > 1 )); then
	echo
	echo "==> [e2e-ui] Итог: прошедших $(( ${#NAMES[@]} - ${#FAILED[@]} )) из ${#NAMES[@]}"
	(( ${#FAILED[@]} == 0 )) || printf '    ✗ %s\n' "${FAILED[@]}"
fi
(( ${#FAILED[@]} == 0 ))
