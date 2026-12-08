VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X github.com/sylphiras/phoenix-panel/internal/version.Version=$(VERSION) \
	-X github.com/sylphiras/phoenix-panel/internal/version.Commit=$(COMMIT)

.PHONY: build web backend dev test lint clean

## build: frontend + single phoenix binary in ./bin
build: web backend

web:
	cd web && npm ci && npm run build
	rm -rf internal/webui/dist && mkdir -p internal/webui/dist
	cp -r web/dist/. internal/webui/dist/
	touch internal/webui/dist/.gitkeep

backend:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/phoenix ./cmd/phoenix

## dev: run the backend; run `npm run dev` in web/ alongside it
dev:
	go run ./cmd/phoenix -debug serve

test:
	go test ./...
	cd web && npm run typecheck && npm run i18n:check

lint:
	go vet ./...
	cd web && npm run lint

clean:
	rm -rf bin web/dist
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
