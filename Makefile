# Build and quality targets for devutils.

# Version stamped into the binary: the git tag/commit, or "dev" outside git.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-X main.version=$(VERSION)"

# staticcheck is run through `go run` so nothing has to be installed. It must
# be built with the same Go as this module (go.mod says 1.27): staticcheck's
# own go.mod asks for an older toolchain, and one built with it cannot
# analyze our code. Pinning GOTOOLCHAIN to the active version fixes that.
# The staticcheck version is pinned too, so `make lint` gives the same
# result on every machine until it is bumped here on purpose.
GOVERSION := $(shell go env GOVERSION)
STATICCHECK := GOTOOLCHAIN=$(GOVERSION) go run honnef.co/go/tools/cmd/staticcheck@v0.8.2

# Where `make install` puts the commands; it must be in the PATH.
BINDIR ?= $(HOME)/.local/bin
# Where bash-completion looks for the scripts of the user's own commands.
COMPLETIONDIR ?= $(HOME)/.local/share/bash-completion/completions

.PHONY: build install build-windows test test-integration lint clean

build:
	go build $(LDFLAGS) -o devutils ./cmd/devutils

# dvu is a link to the same binary, which looks at the name it was called by.
install: build
	mkdir -p "$(BINDIR)"
	install -m 755 devutils "$(BINDIR)/devutils"
	ln -sf devutils "$(BINDIR)/dvu"
	mkdir -p "$(COMPLETIONDIR)"
	"$(BINDIR)/devutils" completion bash > "$(COMPLETIONDIR)/devutils"
	"$(BINDIR)/dvu" completion bash > "$(COMPLETIONDIR)/dvu"

# Links need special permissions on Windows, so dvu.exe is a copy there.
build-windows:
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o dist/devutils.exe ./cmd/devutils
	cp dist/devutils.exe dist/dvu.exe

test:
	go test ./...

# Needs a running Docker engine.
test-integration:
	go test -tags integration ./internal/docker/

lint:
	go vet ./...
	go vet -tags integration ./...
	$(STATICCHECK) ./...

clean:
	rm -rf devutils dist
