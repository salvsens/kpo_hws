# Команды проекта «ВышBuild».

.DEFAULT_GOAL := help

SERVICE ?= gateway
GOLANGCI_LINT ?= golangci-lint

## help: показать команды
.PHONY: help
help:
	@sed -n 's/^## /  /p' $(MAKEFILE_LIST)

## run: запустить gateway или выбрать процесс через SERVICE=store / SERVICE=analyze
.PHONY: run
run:
	go run ./cmd/$(SERVICE)

## build: собрать gateway, store и analyze в bin/
.PHONY: build
build:
	go build -o bin/ ./cmd/...

## test: запустить тесты
.PHONY: test
test:
	go test ./...

## test-race: запустить тесты с детектором гонок
.PHONY: test-race
test-race:
	go test -race ./...

## cover: запустить тесты и показать покрытие
.PHONY: cover
cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

## fmt: отформатировать код
.PHONY: fmt
fmt:
	$(GOLANGCI_LINT) fmt

## lint: прогнать линтеры
.PHONY: lint
lint:
	$(GOLANGCI_LINT) run

## lint-config: проверить конфигурацию линтера
.PHONY: lint-config
lint-config:
	$(GOLANGCI_LINT) config verify

## vet: проверить код через go vet
.PHONY: vet
vet:
	go vet ./...

## tidy: синхронизировать зависимости модуля с импортами
.PHONY: tidy
tidy:
	go mod tidy

## check: отформатировать код и выполнить vet, lint и test
.PHONY: check
check: fmt
	$(MAKE) vet lint test
