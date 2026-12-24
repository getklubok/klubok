.PHONY: init
init: install generate-api

# Единая команда для ии-агента
.PHONY: check
check: format lint test

# Установка зависимостей
.PHONY: install
install:
	@bun install --ignore-scripts

# Браузер для UI-стенда (front/e2e, make e2e-ui из корня): chromium для playwright.
.PHONY: browser-install
browser-install:
	@bunx playwright install chromium

# Обновление зависимостей
.PHONY: update
update:
	@bun update

# Аудит безопасности зависимостей: prod only
.PHONY: audit
audit:
	@bunx cve-lite-cli ./ --prod-only
	@bun audit --prod

# Полный аудит безопасности зависимостей: dev и prod
.PHONY: audit-full
audit-full:
	@bunx cve-lite-cli ./
	@bun audit

# Проверка устаревших пакетов
.PHONY: outdated
outdated:
	@bun outdated

# Форматирование кода
.PHONY: format
format:
	@bun run format

# Проверка кода
.PHONY: lint
lint:
	@bun run lint
	@bun run check

# Тестирование
.PHONY: test
test:
	@bun run test

# Генерация API
.PHONY: generate-api
generate-api:
	@bunx swagger-typescript-api generate \
		-p ../back/openapi/openapi.yaml \
		-o src/lib \
		--api-class-name="ApiSpec" \
		--name="ApiSpec.ts" \
		--axios \
		--single-http-client \
		--responses \
		--another-array-type \
		--generate-union-enums \
		--module-name-first-tag \
		--unwrap-response-data \
		--silent

.PHONY: mutation
mutation:
	@bun tools/mutation/main.ts $(or $(ARGS),src)

.PHONY: mutation-regenerate
mutation-regenerate:
	@bun tools/mutation/main.ts --regenerate $(or $(ARGS),src)

# Запуск приложения в режиме разработки
.PHONY: run
run:
	@bun run dev
