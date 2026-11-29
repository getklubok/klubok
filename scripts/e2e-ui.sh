#!/usr/bin/env bash

# Запуск UI-стенда (браузерные E2E-сценарии, front/e2e/): требует работающего
# dev-стенда (make dev). Имя сценария — аргумент, по умолчанию realtime-echo.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# Неинтерактивные оболочки могут не загружать профиль пользователя: добавляем
# типовые каталоги bun, как это делает scripts/dev.sh.
for dir in "$HOME/.local/bin" "$HOME/.bun/bin"; do
	if [[ -d "$dir" && ":$PATH:" != *":$dir:"* ]]; then
		export PATH="$dir:$PATH"
	fi
done

SCENARIO="${1:-realtime-echo}"
SCENARIO_PATH="$ROOT/front/e2e/scenarios/$SCENARIO.mjs"

if ! command -v bun >/dev/null 2>&1; then
	echo "❌ bun не найден в PATH — установи bun (https://bun.sh)" >&2
	exit 1
fi

if [[ ! -f "$SCENARIO_PATH" ]]; then
	echo "❌ Сценарий не найден: $SCENARIO_PATH" >&2
	echo "   Доступные сценарии:" >&2
	ls "$ROOT/front/e2e/scenarios/"*.mjs 2>/dev/null | xargs -n1 basename | sed 's/\.mjs$//' | sed 's/^/   - /' >&2
	exit 1
fi

if ! curl -sf -o /dev/null http://localhost:5173/ || ! curl -sf -o /dev/null http://localhost:5172/api/health/live; then
	echo "❌ Dev-стенд не запущен — сначала сделай make dev из корня проекта" >&2
	exit 1
fi

cd "$ROOT/front"
exec bun "$SCENARIO_PATH"
