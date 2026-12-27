# 仅构建本机当前 GOOS/GOARCH 目标（不交叉编译），生产后端固定 CGO_ENABLED=0。
BINARY_DIR := bin
BINARY_NAME := $(shell go env GOOS | grep -q windows && echo docnumhub.exe || echo docnumhub)

.PHONY: all web test build run docker clean

all: test build

web:
	cd web && npm run build

test:
	go vet ./cmd/... ./internal/...
	go test ./... -count=1

build: web
	CGO_ENABLED=0 go build -trimpath -o $(BINARY_DIR)/$(BINARY_NAME) ./cmd/docnumhub

run: build
	./$(BINARY_DIR)/$(BINARY_NAME) --config ./config.json --data-dir ./data

docker:
	docker compose build

clean:
	rm -rf bin web/dist/assets
