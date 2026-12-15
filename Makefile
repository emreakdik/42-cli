BINARY := intra
INSTALL_DIR ?= $(HOME)/.local/bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w \
	-X github.com/emreakdik/42-cli/internal/version.Version=$(VERSION) \
	-X github.com/emreakdik/42-cli/internal/version.Commit=$(COMMIT) \
	-X github.com/emreakdik/42-cli/internal/version.Date=$(DATE)

.PHONY: all build install test vet fmt clean

all: build

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o bin/$(BINARY) ./cmd/intra

install:
	@if command -v go >/dev/null 2>&1; then \
		$(MAKE) build && \
		mkdir -p "$(INSTALL_DIR)" && \
		install -m 755 "bin/$(BINARY)" "$(INSTALL_DIR)/$(BINARY)" && \
		echo "Installed $(BINARY) to $(INSTALL_DIR)/$(BINARY)"; \
	else \
		echo "Go toolchain not found; downloading prebuilt release binary instead..."; \
		INSTALL_DIR="$(INSTALL_DIR)" sh ./scripts/install.sh; \
	fi

test:
	go test -race -cover ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

clean:
	rm -rf bin dist coverage.out
