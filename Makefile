.DEFAULT_GOAL := all

.PHONY: all cli notices test test-backend test-frontend e2e

CLI_LDFLAGS := -s -w $(if $(CLI_VERSION),-X s2d/internal/core.Version=$(CLI_VERSION))

all:
	mkdir -p bin
	cd web && npm ci
	cd web && npm run build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/s2d-server ./cmd/s2d-server

cli:
	mkdir -p bin/cli
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(CLI_LDFLAGS)" -o bin/cli/s2d-linux-amd64 ./cmd/s2d
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="$(CLI_LDFLAGS)" -o bin/cli/s2d-linux-arm64 ./cmd/s2d
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(CLI_LDFLAGS)" -o bin/cli/s2d-windows-amd64.exe ./cmd/s2d
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="$(CLI_LDFLAGS)" -o bin/cli/s2d-windows-arm64.exe ./cmd/s2d

notices:
	cd web && npm ci
	python3 scripts/third-party-notices.py --output bin/THIRD_PARTY_NOTICES.txt

test: test-backend test-frontend

test-backend:
	./scripts/test-backend.sh

test-frontend:
	cd web && npm test

e2e:
	./scripts/e2e.sh
