GO ?= go

.PHONY: build check test
build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/session-map ./cmd/session-map

check:
	$(GO) vet ./...

test:
	$(GO) test ./...
