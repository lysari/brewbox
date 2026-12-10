> Provisional: generated for a new project. Re-run `/everyday-agent:agents init` once the first features exist.

# Project Rules

## Tech Stack
- Goal: `brewbox` — standalone CLI for per-project Homebrew package isolation
- Target Platforms: macOS (Apple Silicon & Intel)
- Language & Framework: Go (1.27, standard library)
- Package Manager: Go modules (`go.mod`)

## Architecture & Directory Map

```text
brewbox/
├── cmd/
│   └── brewbox/        # Minimal CLI entry point (main.go)
├── internal/           # Private domain packages (config, cli, prefix, etc.)
├── bin/                # Compiled CLI binary (bin/brewbox)
├── brewbox.json        # Example project manifest / schema
├── README.md           # Project overview and usage
├── ROADMAP.md          # Phased roadmap and architecture notes
└── .brewbox/           # Per-project runtime Homebrew prefix (gitignored)
```

- `cmd/brewbox/`: Minimal entry point that parses flags/subcommands, wires dependencies, and exits with status codes.
- `internal/`: Private application packages organized by domain responsibility.
- `bin/`: Output directory for the compiled `brewbox` binary.
- New feature code belongs in: `internal/<domain>/`
- Shared primitives belong in: `internal/<domain>/` (only extracted when shared across 3+ places)

## Import Aliases & Paths
- None yet (use standard Go module import paths from `go.mod`).

## Naming Conventions
- Files: `snake_case.go` (tests in `*_test.go`)
- Packages: short, lowercase single-word names under `internal/`
- Identifiers: Go standard (`PascalCase` exported, `camelCase` unexported)
- Domain terms: Use `manifest` (`brewbox.json`), `prefix` (`.brewbox/`), and `isolated` / `host` package sources.

## Core Shared Helpers (Do Not Duplicate)
- None yet.

## UI & Styling Conventions (If applicable)
- Not applicable (CLI tool).

## Verification Commands
- Lint: `go vet ./...`
- Typecheck: `go build ./...`
- Test: `go test ./...`
- Build: `go build -o bin/brewbox ./cmd/brewbox`

## Decisions
- Goal: `brewbox` standalone CLI for per-project Homebrew package isolation, answered 2026-12-10
- Target platforms: macOS only (Apple Silicon & Intel), answered 2026-12-10
- Language: Go (compiled single binary CLI), following `coding/frameworks/golang/rules.md`, answered 2026-12-10
- Test runner: `go test` (Go built-in test runner), answered 2026-12-10
