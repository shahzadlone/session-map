GO ?= go

.PHONY: build check test generate-vive check-vive
build:
	mkdir -p bin
	CGO_ENABLED=1 $(GO) build -trimpath -o bin/session-map ./cmd/session-map

check:
	$(GO) vet ./...

test:
	$(GO) test ./...

# Installation compiles the checked-in C. Only regeneration needs Vive.
generate-vive:
	sh tools/vive-native.sh

check-vive:
	sh tools/vive-native.sh --check
