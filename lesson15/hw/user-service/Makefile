# На хосте нет Go, поэтому все цели запускаются в контейнере golang:1.27-alpine.
# Контейнер работает от текущего пользователя, кэши модулей и сборки лежат в CACHE.
IMAGE    ?= zaboich/user-service:amd64
GO_IMAGE ?= golang:1.27-alpine
CACHE    ?= $(HOME)/.cache/user-service
# Флаги для go test, например make test-integration TEST_FLAGS=-v
TEST_FLAGS ?=

TEST_NET      = otus-user-service-test
TEST_DB       = otus-user-service-test-db
TEST_DB_USER  = app
TEST_DB_PASSWORD = test
TEST_DB_NAME  = users

# Общие параметры запуска утилит Go в контейнере. Образ и команда
# добавляются после $(GO_RUN), как в целях ниже.
# GO_RUN_EXTRA задаётся только для test-integration: контейнеру с утилитами Go
# нужна общая сеть с временной базой данных.
GO_RUN_EXTRA ?=
GO_RUN = docker run --rm --user "$(shell id -u):$(shell id -g)" $(GO_RUN_EXTRA) \
	-e HOME=/tmp -e GOFLAGS=-buildvcs=false -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod \
	-v "$(CURDIR)":/src -v "$(CACHE)/build:/cache/build" -v "$(CACHE)/mod:/cache/mod" -w /src

.PHONY: fmt vet test test-integration image
fmt: | cache
	$(GO_RUN) $(GO_IMAGE) gofmt -l -w .
vet: | cache
	$(GO_RUN) $(GO_IMAGE) go vet ./...
test: | cache
	$(GO_RUN) $(GO_IMAGE) go test $(TEST_FLAGS) ./...

# Юнит-тесты и интеграционные тесты хранилища. Для тестов хранилища
# поднимается временный PostgreSQL в отдельной сети, его адрес тесты получают
# в TEST_DATABASE_URL.
test-integration: GO_RUN_EXTRA = --network $(TEST_NET)
test-integration: | cache
	@set -e; \
	trap 'docker rm -f $(TEST_DB) >/dev/null 2>&1 || true; docker network rm $(TEST_NET) >/dev/null 2>&1 || true' EXIT; \
	docker network create $(TEST_NET) >/dev/null; \
	docker run -d --rm --name $(TEST_DB) --network $(TEST_NET) \
		-e POSTGRES_USER=$(TEST_DB_USER) -e POSTGRES_PASSWORD=$(TEST_DB_PASSWORD) -e POSTGRES_DB=$(TEST_DB_NAME) \
		postgres:17-alpine >/dev/null; \
	until docker exec $(TEST_DB) pg_isready -h 127.0.0.1 -U $(TEST_DB_USER) -d $(TEST_DB_NAME) >/dev/null 2>&1; do sleep 1; done; \
	$(GO_RUN) -e TEST_DATABASE_URL=postgres://$(TEST_DB_USER):$(TEST_DB_PASSWORD)@$(TEST_DB):5432/$(TEST_DB_NAME)?sslmode=disable \
		$(GO_IMAGE) go test $(TEST_FLAGS) ./...

image:
	docker buildx build --platform linux/amd64 -t $(IMAGE) --load .

cache:
	@mkdir -p $(CACHE)/build $(CACHE)/mod
