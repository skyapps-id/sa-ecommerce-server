APP_NAME := server
BUILD_DIR := bin
MAIN := ./cmd/rest/
MIGRATE_MAIN := ./cmd/migrate/

.PHONY: build run dev clean tidy test vet lint migrate-up migrate-down migrate-status swag up down admin-create backup restore seed demo disposable-domains routing-data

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

# A backup in BACKUP_DIR (RFC 0025); put one back with make restore FILE=name, the server stopped.
backup:
	go run ./cmd/backup create

restore:
	go run ./cmd/backup restore "$(FILE)"

# Sample catalog for development (safe to run again).
seed:
	go run ./cmd/seed

# Play the demo store's days since the last run, up to yesterday; months are closed by hand.
# Every morning by itself: scripts/demo-daily.sh install
demo:
	./scripts/demo-daily.sh

# Refresh the throwaway email domains refused at registration.
disposable-domains:
	go run ./internal/pkg/disposable/gen
	go test ./internal/pkg/disposable

# Roads for the routing server (RFC 0023 §8), from OpenStreetMap. BBOX is south,west,north,east;
# several areas are separated by a space, one around each branch that delivers itself.
# For a whole province, put a Geofabrik extract at data/osrm/area.osm.pbf and run the same three osrm steps on it.
BBOX ?= -7.02,107.50,-6.80,107.76 -6.31,106.76,-6.16,106.86
OSRM_DIR ?= data/osrm
OSRM = docker run --rm -v "$(CURDIR)/$(OSRM_DIR):/data" ghcr.io/project-osrm/osrm-backend:latest
routing-data:
	mkdir -p $(OSRM_DIR)
	curl -fsS --compressed -m 900 -A routing-setup/1.0 -o $(OSRM_DIR)/area.osm --data-urlencode 'data=[out:xml][timeout:180];($(foreach b,$(BBOX),way["highway"~"^(motorway|trunk|primary|secondary|tertiary|unclassified|residential|living_street|service|.*_link)$$"]($(b));rel["type"="restriction"]($(b));));(._;>;);out;' https://overpass-api.de/api/interpreter
	$(OSRM) osrm-extract -p /opt/car.lua /data/area.osm
	$(OSRM) osrm-partition /data/area.osrm
	$(OSRM) osrm-customize /data/area.osrm
