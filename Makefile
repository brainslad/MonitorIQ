VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || cat VERSION)
LDFLAGS := -s -w
DIST := dist

.PHONY: build test vet dist clean run check-version

# The program shows the number in the VERSION file: a v* release must match it.
check-version:
	@case "$(VERSION)" in v[0-9]*-*) ;; v[0-9]*) test "$(VERSION)" = "v$$(cat VERSION)" || \
		{ echo "The VERSION file says $$(cat VERSION), not $(VERSION)." >&2; exit 1; } ;; esac

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/monitoriq ./cmd/monitoriq

test:
	go test ./...

vet:
	go vet ./...

# Builds ready-to-install .tar.gz packages (binary + install.sh) for amd64 and arm64.
dist: clean check-version
	@for arch in amd64 arm64; do \
		name=monitoriq-$(VERSION)-linux-$$arch; dir=$(DIST)/$$name; \
		mkdir -p $$dir/deploy; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$dir/monitoriq ./cmd/monitoriq || exit 1; \
		cp -r install.sh uninstall.sh README.md LICENSE NOTICE VERSION $$dir/; cp -r deploy/* $$dir/deploy/; \
		tar -C $(DIST) -czf $(DIST)/$$name.tar.gz $$name; rm -rf $$dir; \
		echo "$(DIST)/$$name.tar.gz"; \
	done
	cd $(DIST) && sha256sum *.tar.gz > SHA256SUMS

run: build
	./bin/monitoriq --env ./monitoriq.env serve

clean:
	rm -rf bin $(DIST)
