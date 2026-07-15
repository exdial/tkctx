# Contributing

## Development environment

The project requires Go 1.26 or newer. The pinned toolchain can be installed with [mise](https://mise.jdx.dev/):

```bash
mise install
```

Run Go commands through mise when Go is not available globally:

```bash
mise exec -- go test ./...
```

## Before opening a pull request

Format and validate the project:

```bash
gofmt -w .
go mod tidy
go vet ./...
go test -race ./...
go build -trimpath -o tkctx .
```

Keep changes focused, update tests for behavior changes, and update the README when the command-line interface changes.
