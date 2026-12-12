GO ?= go

.PHONY: build check test check-vive
build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/session-map ./cmd/session-map

check:
	$(GO) vet ./...

test:
	$(GO) test ./...

# Separate from the offline Go build. Recompiles both procedures with the
# pinned Linux toolchain and checks native vs reference vs shipped tables.
check-vive:
	sh internal/viveplan/generate.sh --check
