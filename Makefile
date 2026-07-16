GO ?= go
BINARY ?= tkctx
GOFLAGS ?=
LDFLAGS ?= -s -w

.PHONY: all build install

all: build

build:
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -trimpath -ldflags '$(LDFLAGS)' -o ./$(BINARY) .

install:
	CGO_ENABLED=0 $(GO) install $(GOFLAGS) -trimpath -ldflags '$(LDFLAGS)' .
