<p align="center">
  <img src="assets/logo.png" alt="brewbox logo" width="160" />
</p>

<h1 align="center">brewbox</h1>

<p align="center">
  Standalone macOS CLI (Apple Silicon &amp; Intel) for per-project Homebrew package isolation.
</p>

`brewbox` gives each repository a project-local Homebrew prefix in `.brewbox/` declared in `brewbox.json`, while letting non-relocatable or shared system tools stay on host Homebrew (`"source": "host"`). It compiles to a single Go binary with zero third-party dependencies.

## Quick Start

Requires macOS with host Homebrew installed and Go 1.27+ to build from source.

```sh
# Build the CLI binary
go build -o bin/brewbox ./cmd/brewbox

# Optional: symlink onto your PATH
ln -sf "$(pwd)/bin/brewbox" /usr/local/bin/brewbox
```

Initialize a project, add packages, and enter the project environment:

```sh
# Create brewbox.json, .brewbox/, and add .brewbox/ to .gitignore
brewbox init

# Add an isolated package (default), a versioned formula, and a host package
brewbox add jq
brewbox add node --version 22
brewbox add git --host

# Reconcile .brewbox/, verify host packages, and write brewbox.lock
brewbox install

# Enter an interactive subshell with the project PATH and env
brewbox shell

# Or run a single command or named script without entering a subshell
brewbox run -- jq --version
```

## AI Agent Prompt (Existing Projects)

Copy and paste this prompt into your AI coding agent inside an existing repository to onboard it to `brewbox`:

```text
Set up `brewbox` for this repository without breaking existing configuration:

1. Verify `brewbox` is installed and available on `PATH` (run `brewbox --version`). If it is missing, stop and tell me how to install or build it.
2. Inspect existing project files (`Brewfile`, `package.json`, `.nvmrc`, `.node-version`, `pyproject.toml`, `.python-version`, `go.mod`, `Makefile`, CI workflows, etc.) to detect required CLI tools, runtime versions, environment variables, and common project scripts.
3. Initialize `brewbox` safely:
   - Do not overwrite an existing `brewbox.json`; if one already exists, update it in place.
   - Otherwise run `brewbox init`, and if a `Brewfile` exists, import its formulas with `brewbox import Brewfile`.
4. Add detected Homebrew packages with the right isolation strategy:
   - Use `--isolated` (default) for relocatable CLI tools, passing `--version <v>` for versioned formulas (for example, `brewbox add node --version 22`).
   - Use `--host` for non-relocatable or shared system formulas (such as `git`, `python@3.12`, or `openssl@3`) to avoid slow source builds.
5. Update `brewbox.json` to configure:
   - `env` for non-secret project environment variables.
   - `scripts` for common dev/test/lint commands (and `init_hook` if helpful when entering `brewbox shell`).
   - `"mode"`: keep `"relaxed"` by default, or set `"strict"` if isolation from global Homebrew is needed.
6. Run `brewbox install` to reconcile `.brewbox/` and generate `brewbox.lock`.
7. Verify the setup with `brewbox doctor` and `brewbox status`, and confirm `.brewbox/` is in `.gitignore` (keeping `brewbox.json` and `brewbox.lock` tracked).
8. Summarize the detected tools, `--isolated` vs `--host` choices, configured `env`/`scripts`/`mode`, and any warnings or manual follow-up steps.
```

## Command Reference

Global flags: `-h`, `--help` (show help), `-v`, `--version` (show version).

| Command | Usage | Description |
|---|---|---|
| `init` | `brewbox init` | Create `brewbox.json`, initialize `.brewbox/`, and add `.brewbox/` to `.gitignore`. |
| `add` | `brewbox add <pkg> [--isolated\|--host] [--version <v>]` | Add a package to `brewbox.json` and install it into `.brewbox/` (`--isolated`, default) or verify it on host Homebrew (`--host`). Use `--version <v>` for versioned formulas (e.g. `node@22`). |
| `remove` | `brewbox remove <pkg>` | Remove a package from `brewbox.json` and uninstall it from `.brewbox/` if isolated. |
| `install` | `brewbox install [--frozen]` | Reconcile `.brewbox/` with `brewbox.json`, verify host packages, sync strict-mode shims, and write `brewbox.lock`. With `--frozen`, fail if `brewbox.lock` is missing, out of sync, or has mismatched bottle metadata. |
| `update` | `brewbox update [pkg...]` | Upgrade all (or specified) isolated packages in `.brewbox/` and refresh `brewbox.lock`. |
| `pin` | `brewbox pin <pkg>@<version>` | Extract an exact formula version into `.brewbox/tap/`, install it, and record it in `brewbox.json`. |
| `shell` | `brewbox shell` | Start an interactive subshell (`$SHELL`, default `/bin/zsh`) with the project `PATH`, `env`, `[brewbox]` prompt prefix, and optional `scripts.init_hook`. |
| `run` | `brewbox run <script> [args...]`<br>`brewbox run [--] <cmd> [args...]` | Run a named script from `brewbox.json` or a direct command inside the project environment. Use `--` to force a direct command when a script shares the same name. |
| `status` | `brewbox status` | Show project root, `.brewbox/` bootstrap state, active mode, host-shim state, declared packages, and drifted isolated packages. |
| `doctor` | `brewbox doctor` | Diagnose host Homebrew, prefix health, missing packages, drift, and bottle relocatability. Exits non-zero when issues are found. |
| `clean` | `brewbox clean [--reset]` | Prune unused isolated packages and orphaned dependencies from `.brewbox/`. Pass `--reset` to remove `.brewbox/` completely. |
| `shellenv` | `brewbox shellenv` | Print POSIX `export` statements for `BREWBOX_ACTIVE`, `BREWBOX_ROOT`, `BREWBOX_MODE`, `PATH`, and `env` overrides (`eval "$(brewbox shellenv)"`). |
| `generate` | `brewbox generate direnv [--force]` | Generate `.envrc` for `direnv` integration. Pass `--force` to overwrite an existing `.envrc`. |
| `global` | `brewbox global <init\|add\|remove\|list\|path>` | Manage user-wide defaults in `~/.config/brewbox/brewbox.json`. `global add` accepts `[--isolated\|--host] [--version <v>]`. |
| `import` | `brewbox import <Brewfile> [--isolated\|--host]` | Import Homebrew formulas from a `Brewfile` into `brewbox.json` (`--isolated` by default). |
| `export` | `brewbox export --brewfile [-o\|--output <path>]` | Export `brewbox.json` packages as a Homebrew `Brewfile` to stdout or a file. |
| `completion` | `brewbox completion <zsh\|bash\|fish>` | Output shell completion scripts for `zsh`, `bash`, or `fish`. |

### Shell Completion

```sh
# zsh
eval "$(brewbox completion zsh)"

# bash
eval "$(brewbox completion bash)"

# fish
brewbox completion fish | source
```

## `brewbox.json` Schema

```json
{
  "version": 1,
  "name": "my-service",
  "mode": "strict",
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
  },
  "env": {
    "NODE_ENV": "development"
  },
  "scripts": {
    "init_hook": "echo 'Ready in $BREWBOX_ROOT'",
    "check": "node --version && jq --version && git --version"
  }
}
```

- **`version`** (required, `1`): Manifest schema version.
- **`name`** (optional): Display name shown when entering `brewbox shell` (defaults to the project directory name).
- **`mode`** (optional, `"relaxed"` | `"strict"`): PATH isolation mode. Defaults to `"relaxed"`.
- **`packages`** (required): Map of package names to `{ "source": "isolated" | "host", "version": "<optional>" }`.
  - `"isolated"` installs the formula into `.brewbox/` using relocatable bottles.
  - `"host"` verifies the formula is installed on host Homebrew (useful for non-relocatable bottles such as `python@3.12` or shared tools like `git`).
  - `"version"` resolves to `<name>@<version>` when `<name>` does not already contain `@`.
- **`env`** (optional): Key-value environment variables injected into `shell`, `run`, and `shellenv`. `PATH` and `BREWBOX_*` remain managed by `brewbox`.
- **`scripts`** (optional): Named shell commands executed via `brewbox run <script>`. The special key `init_hook` runs automatically when starting `brewbox shell`.

## Strict Mode & `.brewbox/host-shims/`

In default **`relaxed`** mode, `.brewbox/bin` and `.brewbox/sbin` are prepended to your existing `PATH`.

In **`strict`** mode (`"mode": "strict"`):
- Global Homebrew bin directories (`/opt/homebrew/bin`, `/opt/homebrew/sbin`, `/usr/local/bin`, `/usr/local/sbin`) are stripped from `PATH`.
- `brewbox install`, `add`, and `remove` maintain symlinks in `.brewbox/host-shims/` for binaries provided by declared `"host"` packages only.
- `PATH` resolves `.brewbox/bin`, `.brewbox/sbin`, `.brewbox/host-shims`, and standard macOS system paths.
- `BREWBOX_ACTIVE=1`, `BREWBOX_ROOT=<project-dir>`, and `BREWBOX_MODE=<relaxed|strict>` are exported in the project environment.

## Lockfile & CI

Running `brewbox install` or `brewbox update` writes `brewbox.lock` recording each declared package's formula, source, resolved version, tap, and per-platform bottle URL/SHA-256 metadata. Commit both `brewbox.json` and `brewbox.lock` to version control.

In CI, run frozen installs so builds fail immediately if `brewbox.lock` is missing or out of sync with `brewbox.json`:

```sh
brewbox install --frozen
```

This repository includes a reusable macOS composite action at [`.github/actions/setup-brewbox/action.yml`](.github/actions/setup-brewbox/action.yml):

```yaml
jobs:
  build:
    runs-on: macos-latest
    steps:
      - uses: actions/checkout@v4
      - uses: ./.github/actions/setup-brewbox
        with:
          working-directory: .
          frozen: 'true'
          cache: 'true'
      - run: brewbox run check
```

The action builds `brewbox` onto `GITHUB_PATH`, optionally caches `~/Library/Caches/Homebrew` and `.brewbox/`, and runs `brewbox install --frozen` (or `brewbox install` when `frozen: 'false'`).

## `direnv` Integration

Generate a `.envrc` file so entering the project directory automatically activates the `brewbox` environment:

```sh
brewbox generate direnv
direnv allow
```

Generated `.envrc`:

```sh
# Generated by brewbox
watch_file brewbox.json
eval "$(brewbox shellenv)"
```

## Global Defaults

Share default packages, environment variables, or scripts across projects using `~/.config/brewbox/brewbox.json` (or `$XDG_CONFIG_HOME/brewbox/brewbox.json` when `XDG_CONFIG_HOME` is set):

```sh
brewbox global init
brewbox global add jq
brewbox global add git --host
brewbox global list
brewbox global path
```

When `install`, `shell`, `shellenv`, `run`, `status`, or `doctor` runs in a project, global defaults are merged underneath the project's `brewbox.json` — project settings always take precedence.

## `Brewfile` Import & Export

Migrate an existing `Brewfile` into `brewbox.json` or export a `Brewfile` for teams using `brew bundle`:

```sh
# Import formulas from a Brewfile as isolated (default) or host packages
brewbox import Brewfile
brewbox import Brewfile --host

# Export brewbox.json packages to stdout or a file
brewbox export --brewfile
brewbox export --brewfile --output Brewfile
```

## Examples

Ready-to-copy manifests live under [`examples/`](examples/):

- [`examples/hybrid`](examples/hybrid): Strict mode combining `isolated` (`jq`, `ripgrep`) and `host` (`git`) packages with `env` and `scripts.init_hook`.
- [`examples/node`](examples/node): Isolated `node@22` and `jq` alongside host `git`.
- [`examples/python`](examples/python): Host `python@3.12` (non-relocatable bottle) paired with isolated `ripgrep` and `jq`.

## Development & Testing

```sh
# Check formatting
gofmt -l ./cmd ./internal

# Run static analysis
go vet ./...

# Run all tests without caching
go test -count=1 ./...

# Build the CLI binary
go build -o bin/brewbox ./cmd/brewbox
```

See [ROADMAP.md](ROADMAP.md) for architecture notes and milestone history.

## License

`brewbox` is released under the MIT License. See [LICENSE](LICENSE) for details.
