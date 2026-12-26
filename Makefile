APP := adsb-explorer
BUILD := CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"
GO_FILES = find . -name node_modules -prune -o -name '*.go' -print0

.PHONY: all web-build build cross run test vet fmt fmt-check lint test-web licenses licenses-check check

all: check build

# Needs Node 20.19 or newer. Vite empties dist/, so restore the committed .gitkeep.
web-build:
	cd web && npm ci --ignore-scripts && npm run build
	touch web/dist/.gitkeep

build: web-build
	$(BUILD) -o bin/$(APP) ./cmd/$(APP)

cross: export GOOS := linux
cross: web-build
	GOARCH=amd64 $(BUILD) -o bin/$(APP)-linux-amd64 ./cmd/$(APP)
	GOARCH=arm64 $(BUILD) -o bin/$(APP)-linux-arm64 ./cmd/$(APP)
	GOARCH=arm GOARM=7 $(BUILD) -o bin/$(APP)-linux-armv7 ./cmd/$(APP)

run: build
	./bin/$(APP) -config config.dev.json

test:
	go test -race ./...

# Needs Node 20.19 or newer. Fails if there are no test files.
test-web:
	cd web && node --test test/*.test.js

vet:
	go vet ./...

fmt:
	$(GO_FILES) | xargs -0 gofmt -w

fmt-check:
	@files=$$($(GO_FILES) | xargs -0 gofmt -l) || exit 1; \
	if [ -n "$$files" ]; then echo "not gofmt-formatted:"; echo "$$files"; exit 1; fi

# Needs golangci-lint v2, built with a Go version at least as new as go.mod.
lint:
	golangci-lint run ./...

# Needs "npm ci" in web/ first. Run it after changing a dependency.
licenses:
	cd web && node tools/third-party.mjs

licenses-check:
	cd web && node tools/third-party.mjs --check

check: fmt-check vet lint test test-web
