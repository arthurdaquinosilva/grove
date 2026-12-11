BINARY  := grove
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# tuikit is a private module: fetch it from GitHub with your git
# credentials rather than the public module proxy.
export GOPRIVATE ?= github.com/arthurdaquinosilva/*

.PHONY: build run check test frames live-frames screenshots fuzz

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/grove

run: build
	./bin/$(BINARY)

check: ## gofmt + vet + tests
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test ./...

test:
	go test ./...

frames: ## print every view at every size
	TUIKIT_DUMP=1 go test ./internal/ui -run TestDumpFrames -count=1 -v

live-frames: ## print frames rendered from a real repository: make live-frames REPO=~/code/x
	GROVE_LIVE=$(abspath $(or $(REPO),.)) TUIKIT_DUMP=1 go test ./internal/ui -run TestLiveFrames -count=1 -v

screenshots: ## write docs/*.svg from the demo repository
	@mkdir -p docs
	GROVE_SCREENSHOTS=$(CURDIR)/docs go test ./internal/ui -run TestScreenshots -count=1 -v | grep wrote

FUZZTIME ?= 30s

fuzz: ## run every fuzz target for FUZZTIME each (default 30s)
	@for pkg in ./internal/git ./internal/graph; do \
		for t in $$(go test -list '^Fuzz' $$pkg | grep '^Fuzz'); do \
			echo "== $$pkg $$t"; go test $$pkg -run '^$$' -fuzz "^$$t\$$" -fuzztime $(FUZZTIME) || exit 1; \
		done; \
	done
