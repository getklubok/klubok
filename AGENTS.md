- Обращайся ко мне по имени "Клубок" в каждом своем ответе
- Для запуска `golangci-lint` используй команду `make lint` внутри каталога `./back`
- Для проверки кода используй команду `make check` внутри каталогов `./back` и\или `./front` смотря где были изменения
- Запускай проверки кода только в самом конце реализации, постоянно их дёргать не нужно
- Пиши табличные тесты для golang-кода и используй testify
- Простые ошибки не покрывай тестами (если БД или сервис вернули ошибку)
- Когда пишешь новые unit-тесты, сразу думай надо ли написать fuzzing тесты

<!-- CODEGRAPH_START -->
## CodeGraph

In repositories indexed by CodeGraph (a `.codegraph/` directory exists at the repo root), reach for it BEFORE grep/find or reading files when you need to understand or locate code:

- **MCP tool** (when available): `codegraph_explore` answers most code questions in one call — the relevant symbols' verbatim source plus the call paths between them, including dynamic-dispatch hops grep can't follow. Name a file or symbol in the query to read its current line-numbered source. If it's listed but deferred, load it by name via tool search.
- **Shell** (always works): `codegraph explore "<symbol names or question>"` prints the same output.

If there is no `.codegraph/` directory, skip CodeGraph entirely — indexing is the user's decision.
<!-- CODEGRAPH_END -->

<!-- UI_STAND_START -->
## Dev-серверы и проверка UI

Dev-стенд (БД + back + front) поднимай сам из корня: `make dev`, стоп — `make dev-stop`, статус — `make dev-status`, логи — `make dev-logs ARGS="-f back"`. Приложение — http://localhost:5173, подробности — `docs/5-development/4-ui-stand.md`.

Встроенного браузера обычно нет. Есть — открой тот же адрес (после правок в `./site` — `./site/index.html`); нет — проверяй UI настоящим chromium через `front/e2e`: две изолированные cookie-сессии (окно + инкогнито), перехват WS/HTTP-ошибок, скриншоты в `front/e2e/artifacts/` (читаются как изображения).

```bash
make e2e-ui                       # полный набор сценариев
make e2e-ui ARGS=realtime-echo   # один готовый сценарий, список — front/e2e/scenarios/
cd front && bun e2e/scenarios/<свой>.mjs   # свой временный сценарий
```

- Временный сценарий — в `front/e2e/scenarios/` (каркас — `realtime-echo.mjs`, данные — `createStandData`/`cleanupStandData` из `front/e2e/lib/stand.mjs`), потом удаляй; постоянный — только как регресс, упомяни в `front/e2e/README.md`.
- chromium нет → `cd front && make browser-install`; playwright ругается на системные библиотеки → `bunx playwright install --with-deps chromium` (нужен root) или путь в `E2E_UI_CHROMIUM`. В NixOS браузеру playwright не хватает системных библиотек: если в `PATH` нет chromium — задавай `E2E_UI_CHROMIUM` (`"$(nix-shell -p chromium --run 'command -v chromium')"`), автоматического fallback на nix-shell нет.
- Конфиг стенда (порты, БД, cookie) прогон берёт сам из `.run/stand.env` (пишет `scripts/dev.sh`) и не читает `back/.envrc` / `front/.env.*`; `E2E_UI_*` задавай только для переопределения.
- Стенд пишет напрямую в dev-БД (`docker exec klubok-postgres psql`) — только против локального `make dev`.
<!-- UI_STAND_END -->
