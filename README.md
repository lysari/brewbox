# brewbox

Standalone macOS CLI (Apple Silicon & Intel) for per-project Homebrew package isolation.

## Directory Layout

```text
brewbox/
├── cmd/
│   └── brewbox/        # Minimal CLI entry point (main.go)
├── internal/
│   └── cli/            # CLI flag/subcommand routing and tests
├── bin/                # Compiled CLI binary (bin/brewbox, gitignored)
├── brewbox.json        # Example project manifest
├── README.md           # Project overview and usage
├── ROADMAP.md          # Phased roadmap and architecture notes
└── .brewbox/           # Per-project runtime Homebrew prefix (gitignored)
```

## Build & Test

Requires Go 1.27+ (standard library only, no third-party dependencies).

```sh
# Build the CLI binary
go build -o bin/brewbox ./cmd/brewbox

# Run unit tests
go test ./...

# Run static analysis
go vet ./...
```

## Usage

```sh
./bin/brewbox --help
./bin/brewbox --version
```

Planned v0.1 subcommands (currently stubbed):

- `brewbox init` — Create `brewbox.json`, initialize `.brewbox/`, and update `.gitignore`
- `brewbox add <pkg> [--isolated|--host] [--version <v>]` — Add a package to `brewbox.json` and install or verify it
- `brewbox remove <pkg>` — Remove a package from `brewbox.json` and uninstall if isolated
- `brewbox install` — Reconcile `.brewbox/` with `brewbox.json` and verify host packages
- `brewbox shell` — Start an interactive subshell with the project environment
- `brewbox run -- <cmd>` — Run a single command inside the project environment

## `brewbox.json` Format

Each project declares its dependencies in `brewbox.json` with a package `source` (`isolated` inside `.brewbox/` or `host` on the system Homebrew) and an optional `version`:

```json
{
  "version": 1,
  "packages": {
    "jq": {
      "source": "isolated"
    },
    "node": {
      "source": "isolated",
      "version": "22"
    },
    "git": {
      "source": "host"
    }
  }
}
```

## Roadmap

See [ROADMAP.md](ROADMAP.md) for architecture options, phased milestones (`v0.1` through `v1.0`), and technical risks.
