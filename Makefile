GO ?= go
PYTHON ?= python3
VERSION := $(shell sed -n 's/^const Version = "\([^"]*\)"$$/\1/p' internal/buildinfo/version.go)
ARCHES := amd64 arm64
NODES := $(addprefix node-binaries/goroce-linux-,$(ARCHES))
SDK := $(addprefix sdk/python/,README.md pyproject.toml goroce/__init__.py goroce/client.py goroce/_operations.py)
PACKAGES := $(foreach arch,$(ARCHES),goroce-$(VERSION)-linux-$(arch).tar.gz)
SHA256 := $(shell command -v sha256sum >/dev/null && echo sha256sum || echo shasum -a 256)
export LC_ALL := C
export COPYFILE_DISABLE := 1

.PHONY: build test test-sdk node-binaries release verify FORCE
build:
	$(GO) build -trimpath -o ./goroce ./cmd/goroce

test: test-sdk
	$(GO) test ./...
	$(GO) vet ./...

test-sdk:
	$(PYTHON) sdk/python/generate.py --check
	PYTHONPATH=sdk/python $(PYTHON) -m unittest discover -s sdk/python/tests

# Let Go track source and embedded web, Python and template dependencies.
node-binaries: $(NODES)

node-binaries/goroce-linux-%: FORCE
	mkdir -p node-binaries
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build -trimpath -ldflags='-s -w' -o $@ ./cmd/goroce

# Include both Join architectures with each controller. Only package named
# files, never an entire working directory containing tokens or databases.
release: $(addprefix dist/,$(PACKAGES))
	cd dist && $(SHA256) $(PACKAGES) > SHA256SUMS

dist/goroce-$(VERSION)-linux-%.tar.gz: $(NODES) $(SDK) LICENSE docs/release.md
	@test -n "$(VERSION)" || { echo "Missing GoRoCE version" >&2; exit 1; }
	@set -eu; \
	name="goroce-$(VERSION)-linux-$*"; \
	stage="build/release/$$name"; \
	mkdir -p "$$stage/node-binaries" "$$stage/sdk/python/goroce" dist; \
	for file in $(SDK); do cp "$$file" "$$stage/$$file"; done; \
	cp LICENSE docs/release.md "$$stage/"; \
	cp $(NODES) "$$stage/node-binaries/"; \
	native="$$stage/node-binaries/goroce-linux-$*"; \
	[ "$$native" -ef "$$stage/goroce" ] || ln -f "$$native" "$$stage/goroce"; \
	(cd "$$stage" && $(SHA256) goroce $(NODES) $(SDK) LICENSE release.md > SHA256SUMS); \
	tar -czf "$@.tmp" -C build/release "$$name/goroce" \
		$(addprefix "$$name/",$(NODES) $(SDK)) "$$name/LICENSE" "$$name/release.md" "$$name/SHA256SUMS"; \
	mv "$@.tmp" "$@"; \
	echo "Built $@"

verify:
	cd dist && $(SHA256) -c SHA256SUMS
