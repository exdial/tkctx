GO ?= go
BINARY ?= tkctx
GOFLAGS ?=
LDFLAGS ?= -s -w

.PHONY: all build install fmt fmt-check test vet check snapshot clean

all: build

build:
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -trimpath -ldflags '$(LDFLAGS)' -o ./$(BINARY) .

install:
	CGO_ENABLED=0 $(GO) install $(GOFLAGS) -trimpath -ldflags '$(LDFLAGS)' .

fmt:
	$(GO) fmt $(GOFLAGS) ./...

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		printf 'The following files need gofmt:\n%s\n' "$$unformatted"; \
		exit 1; \
	fi

test:
	$(GO) test $(GOFLAGS) -race -coverprofile=coverage.out ./...

vet:
	$(GO) vet $(GOFLAGS) ./...

check: fmt-check vet test

snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -f ./tkctx coverage.out
	rm -rf dist
