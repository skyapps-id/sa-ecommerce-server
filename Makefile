APP_NAME := server
BUILD_DIR := bin
MAIN := ./cmd/rest/
MIGRATE_MAIN := ./cmd/migrate/

.PHONY: build run dev clean tidy test vet lint migrate-up migrate-down migrate-status swag up down admin-create seed disposable-domains

build:
	go build -o $(BUILD_DIR)/$(APP_NAME) $(MAIN)

run: build
	./$(BUILD_DIR)/$(APP_NAME)

dev:
	go run $(MAIN)

clean:
	rm -rf $(BUILD_DIR)

tidy:
	go mod tidy

test:
	go test ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

migrate-up:
	go run $(MIGRATE_MAIN) up

migrate-down:
	go run $(MIGRATE_MAIN) down

migrate-status:
	go run $(MIGRATE_MAIN) status

swag:
	swag init -g internal/router/echo.go -o docs --parseDependency --parseInternal --useStructName

# Local stack: postgres + migrate + server
up:
	docker compose up -d --build

down:
	docker compose down

# First admin: make admin-create EMAIL=owner@toko.id NAME="Owner" (asks the password)
admin-create:
	go run ./cmd/admin create --email "$(EMAIL)" --name "$(NAME)"

# Sample catalog for development (safe to run again).
seed:
	go run ./cmd/seed

# Refresh the throwaway email domains refused at registration.
disposable-domains:
	go run ./internal/pkg/disposable/gen
	go test ./internal/pkg/disposable
