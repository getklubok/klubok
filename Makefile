.PHONY: init
init:
	@codegraph init
	@openspec init --language "Russian (ru-RU)"

.PHONY: docpages
docpages:
	@docpages -serve 127.0.0.1:7340 docs

.PHONY: require-version
require-version:
	@test -n "$(APP_VERSION)" || { echo "Need to set APP_VERSION"; exit 1; }
	@printf '%s' "$(APP_VERSION)" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+' || { echo "Invalid APP_VERSION: $(APP_VERSION)"; exit 1; }

# PUSH_MINOR=true выставляет CI, только если это старший патч в линии X.Y.
.PHONY: build-docker
build-docker: require-version
	@docker buildx build --sbom=true --provenance=true \
		$(if $(PUSH),--push) \
		$(if $(filter true,$(PUSH_LATEST)),-t ghcr.io/getklubok/klubok:latest) \
		$(if $(filter true,$(PUSH_MINOR)),-t ghcr.io/getklubok/klubok:$(shell echo $(APP_VERSION) | cut -d '.' -f -2)) \
		-t ghcr.io/getklubok/klubok:$(APP_VERSION) \
		--label org.opencontainers.image.revision=$(shell git rev-parse HEAD) \
		--label org.opencontainers.image.version=$(APP_VERSION) \
		--label org.opencontainers.image.created=$(shell date -u +%Y-%m-%dT%H:%M:%SZ) \
		--build-arg APP_VERSION=$(APP_VERSION) \
		-f ./build/Dockerfile .

.PHONY: release
release:
	@$(HOME)/.local/bin/release.sh $(if $(DRY_RUN),--dry-run)

# Управление dev-серверами (БД + back + front), логика в scripts/dev.sh.
# Выборочный таргет передаётся через ARGS: make dev ARGS=back, make dev-logs ARGS="-f back".
.PHONY: dev
dev:
	@bash scripts/dev.sh start $(ARGS)

.PHONY: dev-stop
dev-stop:
	@bash scripts/dev.sh stop $(ARGS)

.PHONY: dev-restart
dev-restart:
	@bash scripts/dev.sh restart $(ARGS)

.PHONY: dev-status
dev-status:
	@bash scripts/dev.sh status || true

# UI-стенд (браузерные E2E-сценарии, front/e2e/README.md): требует работающего
# make dev. Имя сценария через ARGS: make e2e-ui ARGS=realtime-echo.
.PHONY: e2e-ui
e2e-ui:
	@bash scripts/e2e-ui.sh $(ARGS)

.PHONY: dev-logs
dev-logs:
	@bash scripts/dev.sh logs $(ARGS)

# Стенд двух реплик (WSFanout через Redis): логика в scripts/dev-replicas.sh.
# Обе реплики бэка перезапускаются с включённым WSFanout.
.PHONY: dev-replicas
dev-replicas:
	@bash scripts/dev-replicas.sh start

.PHONY: dev-replicas-stop
dev-replicas-stop:
	@bash scripts/dev-replicas.sh stop

.PHONY: dev-replicas-status
dev-replicas-status:
	@bash scripts/dev-replicas.sh status || true

.PHONY: dev-replicas-logs
dev-replicas-logs:
	@bash scripts/dev-replicas.sh logs $(ARGS)
