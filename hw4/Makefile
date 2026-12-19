# Команды проекта «ВышМаркет».

.DEFAULT_GOAL := help

SERVICE ?= gateway
GOLANGCI_LINT ?= golangci-lint
PYTHON ?= python3
DEMO_PROJECT ?= vyshmarket-demo
DEMO_PORT ?= 8083

DEMO_COMPOSE = GATEWAY_PORT="$(DEMO_PORT)" docker compose -p "$(DEMO_PROJECT)"
DEMO_RUN = $(PYTHON) scripts/demo.py --project "$(DEMO_PROJECT)" --port "$(DEMO_PORT)"

## help: показать команды
.PHONY: help
help:
	@sed -n 's/^## /  /p' $(MAKEFILE_LIST)

## run: запустить gateway или выбрать процесс через SERVICE=payments / SERVICE=orders
.PHONY: run
run:
	go run ./cmd/$(SERVICE)

## demo: прогнать сквозные сценарии оплаты, дубликатов, конкурентности и отказа Payments
.PHONY: demo
demo: demo-up
	$(DEMO_RUN) all

## demo-up: запустить демонстрационный проект Compose на порту DEMO_PORT (8083)
.PHONY: demo-up
demo-up:
	$(DEMO_COMPOSE) up --build --wait --wait-timeout 90

## demo-down: остановить демонстрационный проект с сохранением томов
.PHONY: demo-down
demo-down:
	$(DEMO_COMPOSE) down

## build: собрать gateway, payments и orders в bin/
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
