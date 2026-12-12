GO ?= go
OUT ?= bin/session-map

.PHONY: build check test generate-vive check-vive
build:
	@set -eu; mkdir -p "$(dir $(OUT))"; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	CGO_ENABLED=1 $(GO) build -tags vivehost -trimpath -buildmode=c-archive -o "$$tmp/host.a" ./cmd/nativehost; \
	$(CC) $(CPPFLAGS) $(CFLAGS) -std=c11 -Iinternal/nativeentry -Iinternal/viveruntime \
		native/entry/main.c "$$tmp/host.a" $(LDFLAGS) -pthread -o "$(OUT)"

check:
	$(GO) vet ./...

test: build
	SESSION_MAP_TEST_BINARY="$(abspath $(OUT))" $(GO) test ./...

# Installation compiles the checked-in C. Only regeneration needs Vive.
generate-vive:
	sh tools/vive-native.sh

check-vive:
	sh tools/vive-native.sh --check
