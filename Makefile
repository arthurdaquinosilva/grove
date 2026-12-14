BINARY  := grove
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= /usr/local
MANDIR  ?= $(PREFIX)/share/man/man1

.PHONY: build run check test lint frames live-frames screenshots fuzz verify test-git-versions dist formula install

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

lint: ## staticcheck, govulncheck and the man page
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	mandoc -T lint -W warning docs/grove.1

dist: ## release binaries: static Linux and macOS, amd64 and arm64
	mkdir -p dist
	@for os in linux darwin; do for arch in amd64 arm64; do \
		echo "dist/$(BINARY)-$$os-$$arch"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-$$os-$$arch ./cmd/grove || exit 1; \
	done; done
	cd dist && shasum -a 256 $(BINARY)-* > SHA256SUMS
	@ls -lh dist

formula: ## the Homebrew formula for VERSION, from dist/SHA256SUMS (run make dist from the tag first)
	@v=$$(echo $(VERSION) | sed 's/^v//'); case "$$v" in *-*|*dirty*) echo "make formula wants a tagged VERSION, not $$v" >&2; exit 1;; esac; \
	sum() { awk -v f=$(BINARY)-$$1 '$$2 == f { print $$1 }' dist/SHA256SUMS; }; \
	for p in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do [ -n "$$(sum $$p)" ] || { echo "dist/SHA256SUMS lacks $$p" >&2; exit 1; }; done; \
	sed -e "s/@VERSION@/$$v/g" -e "s/@darwin-arm64@/$$(sum darwin-arm64)/" -e "s/@darwin-amd64@/$$(sum darwin-amd64)/" \
		-e "s/@linux-arm64@/$$(sum linux-arm64)/" -e "s/@linux-amd64@/$$(sum linux-amd64)/" \
		-e "s/@man@/$$(shasum -a 256 docs/grove.1 | cut -d' ' -f1)/" packaging/grove.rb.in

# install never builds as root: under sudo, go may not be on the PATH
# (Homebrew puts it in /opt/homebrew/bin), and a build as root would leave
# root-owned files in your module cache. Build with make first, as yourself.
install: ## install the binary and man page under $(PREFIX): make, then sudo make install
	@if [ "$$(id -u)" != 0 ]; then $(MAKE) --no-print-directory build; \
	elif [ ! -x bin/$(BINARY) ]; then \
		echo "bin/$(BINARY) is not built: run make first, as yourself (not with sudo), then sudo make install"; exit 1; \
	elif [ -n "$$(find cmd internal go.mod go.sum -newer bin/$(BINARY) 2>/dev/null | head -n 1)" ]; then \
		echo "bin/$(BINARY) is older than the source: run make first, as yourself (not with sudo), then sudo make install"; exit 1; \
	fi
	install -d $(PREFIX)/bin $(MANDIR)
	install -m 0755 bin/$(BINARY) $(PREFIX)/bin/$(BINARY)
	install -m 0644 docs/grove.1 $(MANDIR)/grove.1

frames: ## print every view at every size
	TUIKIT_DUMP=1 go test ./internal/ui -run TestDumpFrames -count=1 -v

live-frames: ## print frames rendered from a real repository: make live-frames REPO=~/code/x
	GROVE_LIVE=$(abspath $(or $(REPO),.)) TUIKIT_DUMP=1 go test ./internal/ui -run TestLiveFrames -count=1 -v

screenshots: ## write docs/*.svg from the demo repository
	@mkdir -p docs
	GROVE_SCREENSHOTS=$(CURDIR)/docs go test ./internal/ui -run TestScreenshots -count=1 -v | grep wrote

FUZZTIME ?= 30s

fuzz: ## run every fuzz target for FUZZTIME each (default 30s)
	@for pkg in ./internal/git ./internal/graph ./internal/config ./internal/ui; do \
		for t in $$(go test -list '^Fuzz' $$pkg | grep '^Fuzz'); do \
			echo "== $$pkg $$t"; go test $$pkg -run '^$$' -fuzz "^$$t\$$" -fuzztime $(FUZZTIME) || exit 1; \
		done; \
	done

verify: ## check previews against real git in many random repositories (VERIFY=n, default 100)
	@mkdir -p bin
	@GROVE_VERIFY=$(or $(VERIFY),100) go test ./internal/plan -run TestPreviewsMatchGit -count=1 -v -timeout 60m > bin/verify.out 2>&1; \
		s=$$?; grep -E "checked|FAIL|^ok|verify_test" bin/verify.out; exit $$s

# Test binaries built for Linux run against older gits in containers.
# bin/ is under $HOME, which colima shares with its VM.
GIT_IMAGES ?= golang:1.26-bookworm alpine:3.11
GIT_TOO_OLD ?= alpine:3.10
LINUX_ARCH ?= $(shell go env GOARCH)

test-git-versions: ## the tests against git 2.39 and 2.24, and that 2.22 is refused
	@mkdir -p bin/linux
	@for p in git ops repo plan ui; do GOOS=linux GOARCH=$(LINUX_ARCH) CGO_ENABLED=0 go test -c -o bin/linux/$$p.test ./internal/$$p || exit 1; done
	@for img in $(GIT_IMAGES); do \
		docker run --rm -v "$(CURDIR)/bin/linux":/t $$img sh -c \
			'command -v git >/dev/null || apk add -q --no-cache git >/dev/null; git --version; cd /tmp; s=0; \
			for p in git ops repo plan ui; do /t/$$p.test -test.count=1 >/tmp/out 2>&1 || { s=1; grep -v "^        " /tmp/out | tail -20; }; done; \
			[ $$s = 0 ] && echo PASS || { echo FAIL; exit 1; }' || exit 1; \
	done
	@for img in $(GIT_TOO_OLD); do \
		docker run --rm -v "$(CURDIR)/bin/linux":/t $$img sh -c \
			'apk add -q --no-cache git >/dev/null; git --version; cd /tmp; /t/repo.test -test.run TestOldGitRefused -test.v | grep -E "^(---|PASS|FAIL)"' || exit 1; \
	done
