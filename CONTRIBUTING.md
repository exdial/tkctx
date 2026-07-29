# Contributing

## Development

The project requires Go 1.26 or newer. The repository's tool versions can be installed with [mise](https://mise.jdx.dev/):

```bash
mise install
mise exec -- make check
```

Install the Git hook once after cloning:

```bash
mise exec -- pre-commit install
```

The hook fixes common text issues, formats Go files, keeps module metadata tidy, runs `go vet`, and executes race-enabled tests. Run every hook against the complete repository with:

```bash
mise exec -- pre-commit run --all-files
```

Run individual Go commands through mise when Go is not available globally:

```bash
mise exec -- go test ./...
```

The Makefile provides these development commands:

| Command | Purpose |
| --- | --- |
| `make` or `make build` | Build `./tkctx` with release flags. |
| `make install` | Install the CLI with `go install`. |
| `make fmt` | Format all Go packages. |
| `make fmt-check` | Verify that Go files are formatted. |
| `make test` | Run race-enabled tests and write `coverage.out`. |
| `make vet` | Run `go vet` on all packages. |
| `make check` | Run formatting verification, vetting, and tests. |
| `make snapshot` | Build snapshot release artifacts with GoReleaser. |
| `make clean` | Remove `./tkctx`, `dist`, and `coverage.out`. |

`GO`, `BINARY`, `GOFLAGS`, and `LDFLAGS` can be overridden, for example:

```bash
make GO=/path/to/go BINARY=tkctx-dev build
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

## Creating a release

Push a semantic-version tag to start the release workflow:

```bash
git tag v0.1.0
git push origin v0.1.0
```

The workflow runs tests, cross-compiles all supported targets, generates checksums and publishes the archives to a GitHub Release.
