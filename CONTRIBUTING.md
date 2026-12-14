# Contributing to brewbox

Thanks for your interest in contributing to `brewbox`!

## Prerequisites

- macOS (Apple Silicon or Intel)
- [Go](https://go.dev/) 1.27+
- Host [Homebrew](https://brew.sh/)

## Local Development

Run formatting, static analysis, tests, and a local build before opening a pull request:

```sh
gofmt -l ./cmd ./internal
go vet ./...
go test -count=1 ./...
go build -o bin/brewbox ./cmd/brewbox
ln -sf brewbox bin/bbox
./bin/bbox --version
```

`brewbox` uses only the Go standard library (`go.mod` has zero third-party dependencies).

## Pull Request Guidelines

- Keep pull requests focused on a single concern with minimal, readable diffs.
- Add or update unit tests (`*_test.go`) for any behavior you change.
- Update `README.md` or `examples/` if your change affects CLI commands, flags, or `brewbox.json`.
- Do not commit generated artifacts (`.brewbox/`, `bin/`, `homebrew/`, `*.test`, `coverage.out`).
- Ensure `gofmt -l ./cmd ./internal` prints no files and `go vet ./...` and `go test -count=1 ./...` pass.
