APP := adsb-explorer
BUILD := CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"

.PHONY: all build cross run test vet fmt fmt-check lint test-web check

all: check build

build:
	$(BUILD) -o bin/$(APP) ./cmd/$(APP)

cross: export GOOS := linux
cross:
	GOARCH=amd64 $(BUILD) -o bin/$(APP)-linux-amd64 ./cmd/$(APP)
	GOARCH=arm64 $(BUILD) -o bin/$(APP)-linux-arm64 ./cmd/$(APP)
	GOARCH=arm GOARM=7 $(BUILD) -o bin/$(APP)-linux-armv7 ./cmd/$(APP)

run: build
	./bin/$(APP)

test:
	go test -race ./...

# Needs Node 20.19 or newer. No npm packages. Fails if there are no test files.
test-web:
	cd web && node --test *.test.js

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@files=$$(gofmt -l .) || exit 1; \
	if [ -n "$$files" ]; then echo "not gofmt-formatted:"; echo "$$files"; exit 1; fi

# Needs golangci-lint v2, built with a Go version at least as new as go.mod.
lint:
	golangci-lint run ./...

check: fmt-check vet lint test test-web
