<p align="center">
  <img src="assets/logo.png" alt="brewbox logo" width="160" />
</p>

<h1 align="center">brewbox</h1>

<p align="center">
  Standalone macOS CLI (Apple Silicon &amp; Intel) for per-project Homebrew package isolation.
</p>

`brewbox` gives each repository clean per-project Homebrew package isolation declared in `brewbox.json`. By default, it uses a **shared host Homebrew bottle store + project symlink farm** (`.brewbox/host-shims/`) in **`strict`** `PATH` mode: missing host packages auto-install as prebuilt bottles (`--force-bottle`, zero source compiles), keg-only versioned formulas like `node@22` coexist cleanly, and undeclared global Homebrew binaries are stripped from `PATH`. Opt-in isolated `.brewbox/` prefixes remain available via `--isolated` for relocatable formulas (or with `--allow-source-build`). It compiles to a single Go binary with zero third-party dependencies.

## Quick Start

Requires macOS with host Homebrew installed and Go 1.27+ to build from source.

```sh
# Build the CLI binary and optional short alias (bbox)
go build -o bin/brewbox ./cmd/brewbox
ln -sf brewbox bin/bbox

# Optional: symlink brewbox and its short alias bbox onto your PATH
ln -sf "$(pwd)/bin/brewbox" /usr/local/bin/brewbox
ln -sf "$(pwd)/bin/bbox" /usr/local/bin/bbox
```

Initialize a project, add packages, and enter the project environment:

```sh
# Create brewbox.json, .brewbox/, and add .brewbox/ to .gitignore
brewbox init

# Add host packages (default: bottle-only install into host Homebrew + .brewbox/host-shims/)
brewbox add jq
brewbox add node --version 22
brewbox add git

# Or opt into a project-local .brewbox/ prefix for a relocatable formula
brewbox add ripgrep --isolated

# Auto-install missing host packages (bottles only), reconcile isolated packages, sync shims, and write brewbox.lock
brewbox install

# Enter an interactive subshell with the project PATH and env (strict mode by default)
brewbox shell

# Or run a single command or named script without entering a subshell
brewbox run -- jq --version

# Run a command with temporary Homebrew formula shims (no brewbox.json needed)
brewbox with php@8.3 -- php -v

# Direct passthrough with automatic PHP/Node/Python runtime detection & retry
# (every command also works via the short `bbox` alias)
brewbox laravel new example-app --go
bbox laravel new example-app --go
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
   - Use the default `--host` source for all standard and versioned formulas (for example, `brewbox add jq`, `brewbox add node --version 22`, `brewbox add python@3.12`, `brewbox add git`) — `brewbox` installs prebuilt bottles (`--force-bottle`, zero source compiles) into host Homebrew and exposes only declared packages via `.brewbox/host-shims/`.
   - Only pass `--isolated` when a relocatable formula truly needs a project-local `.brewbox/` prefix; avoid `--allow-source-build` unless compiling from source is explicitly required.
5. Update `brewbox.json` to configure:
   - `env` for non-secret project environment variables.
   - `scripts` for common dev/test/lint commands (and `init_hook` if helpful when entering `brewbox shell`).
   - `"mode"`: keep the default `"strict"` (strips global Homebrew bin dirs from `PATH` and exposes declared packages via `.brewbox/host-shims/`), or set `"relaxed"` only if the project needs ambient global Homebrew tools on `PATH`.
6. Run `brewbox install` to auto-install missing host bottles, reconcile any isolated packages, sync `.brewbox/host-shims/`, and generate `brewbox.lock`.
7. Verify the setup with `brewbox doctor` and `brewbox status`, and confirm `.brewbox/` is in `.gitignore` (keeping `brewbox.json` and `brewbox.lock` tracked).
8. Summarize the detected tools, `--host` vs `--isolated` choices, configured `env`/`scripts`/`mode`, and any warnings or manual follow-up steps.
```

## Command Reference

Global flags: `-h`, `--help` (show help), `-v`, `--version` (show version).

| Command | Usage | Description |
|---|---|---|
| `init` | `brewbox init` | Create `brewbox.json`, initialize `.brewbox/`, and add `.brewbox/` to `.gitignore`. |
| `add` | `brewbox add <pkg> [--host\|--isolated] [--version <v>] [--allow-source-build]` | Add a package to `brewbox.json` and install it via host Homebrew (`--host`, default, bottle-only via `--force-bottle`, exposed in `.brewbox/host-shims/`) or into `.brewbox/` (`--isolated`, opt-in). Non-relocatable `--isolated` formulas are blocked unless `--allow-source-build` is passed. Use `--version <v>` for versioned formulas (e.g. `node@22`). |
| `remove` | `brewbox remove <pkg>` | Remove a package from `brewbox.json` and its shim in `.brewbox/host-shims/` (or uninstall it from `.brewbox/` if isolated). |
| `install` | `brewbox install [--frozen] [--allow-source-build]` | Auto-install missing host packages (bottles only via `--force-bottle`), reconcile any isolated packages in `.brewbox/`, sync `.brewbox/host-shims/`, and write `brewbox.lock`. With `--frozen`, fail if `brewbox.lock` is missing, out of sync, or has mismatched bottle metadata. Pass `--allow-source-build` to allow compiling non-relocatable isolated formulas from source. |
| `update` | `brewbox update [pkg...]` | Upgrade all (or specified) isolated packages in `.brewbox/` and refresh `brewbox.lock`. Host packages are left untouched with a `brew upgrade <formula>` hint. |
| `pin` | `brewbox pin <pkg>@<version>` | Extract an exact formula version into `.brewbox/tap/`, install it, and record it in `brewbox.json`. |
| `shell` | `brewbox shell` | Start an interactive subshell (`$SHELL`, default `/bin/zsh`) with the project `PATH`, `env`, `[brewbox]` prompt prefix, and optional `scripts.init_hook`. |
| `run` | `brewbox run <script> [args...]`<br>`brewbox run [--] <cmd> [args...]` | Run a named script from `brewbox.json` or a direct command inside the project environment. Use `--` to force a direct command when a script shares the same name. |
| `with` | `brewbox with [-y\|--yes] <pkg>[,<pkg>...] -- <cmd> [args...]` | Run a command with temporary host Homebrew shims prepended to `PATH` without creating `brewbox.json` or `.brewbox/`. Missing formulas prompt to install prebuilt bottles (or auto-install with `-y`/`--yes`). |
| `<cmd>` | `brewbox <cmd> [args...]` | Direct passthrough for any command on `PATH` (for example, `brewbox laravel new example-app --go`). Detects PHP, Node, and Python version requirements from project files or stderr mismatches, prompts to install missing bottles, and retries once with temporary shims. |
| `status` | `brewbox status` | Show project root, `.brewbox/` bootstrap state, active mode, host-shim state, declared packages, and drifted isolated packages. |
| `doctor` | `brewbox doctor` | Diagnose host Homebrew, shims, prefix health, missing packages, drift, and bottle relocatability. Exits non-zero when issues are found. |
| `clean` | `brewbox clean [--reset]` | Prune unused isolated packages and orphaned dependencies from `.brewbox/`. Pass `--reset` to remove `.brewbox/` completely. |
| `shellenv` | `brewbox shellenv` | Print POSIX `export` statements for `BREWBOX_ACTIVE`, `BREWBOX_ROOT`, `BREWBOX_MODE`, `PATH`, and `env` overrides (`eval "$(brewbox shellenv)"`). |
| `generate` | `brewbox generate direnv [--force]` | Generate `.envrc` for `direnv` integration. Pass `--force` to overwrite an existing `.envrc`. |
| `global` | `brewbox global <init\|add\|remove\|list\|path>` | Manage user-wide defaults in `~/.config/brewbox/brewbox.json`. `global add` accepts `[--host\|--isolated] [--version <v>]` (`--host` by default). |
| `import` | `brewbox import <Brewfile> [--host\|--isolated]` | Import Homebrew formulas from a `Brewfile` into `brewbox.json` (`--host` by default). |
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
    "node": {
      "source": "host",
      "version": "22"
    },
    "git": {
      "source": "host"
    },
    "jq": {
      "source": "isolated"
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
- **`mode`** (optional, `"strict"` | `"relaxed"`): PATH isolation mode. Defaults to `"strict"`.
- **`packages`** (required): Map of package names to `{ "source": "host" | "isolated", "version": "<optional>" }`.
  - `"host"` (default) installs the formula into host Homebrew as a prebuilt bottle (`--force-bottle`, zero source builds) if missing, and exposes its binaries in `.brewbox/host-shims/`. Keg-only versioned formulas like `node@22` coexist cleanly without colliding in global `PATH`.
  - `"isolated"` (opt-in) installs the formula into a project-local `.brewbox/` prefix. Non-relocatable formulas are blocked unless `--allow-source-build` is explicitly passed on `add` or `install`.
  - `"version"` resolves to `<name>@<version>` when `<name>` does not already contain `@`.
- **`env`** (optional): Key-value environment variables injected into `shell`, `run`, and `shellenv`. `PATH` and `BREWBOX_*` remain managed by `brewbox`.
- **`scripts`** (optional): Named shell commands executed via `brewbox run <script>`. Each value can be a single command string or an array of command strings executed sequentially (stopping on the first non-zero exit). The special key `init_hook` runs automatically when starting `brewbox shell`.

## Strict & Relaxed Mode (`.brewbox/host-shims/`)

In default **`strict`** mode (`"mode": "strict"`, or omitted):
- Global Homebrew bin directories (`/opt/homebrew/bin`, `/opt/homebrew/sbin`, `/usr/local/bin`, `/usr/local/sbin`) are stripped from `PATH`.
- `brewbox install`, `add`, and `remove` maintain symlinks in `.brewbox/host-shims/` for binaries provided by declared `"host"` packages only (including keg-only formulas like `node@22`).
- `PATH` resolves `.brewbox/bin`, `.brewbox/sbin`, `.brewbox/host-shims`, and standard macOS system paths.
- `BREWBOX_ACTIVE=1`, `BREWBOX_ROOT=<project-dir>`, and `BREWBOX_MODE=<strict|relaxed>` are exported in the project environment.

In opt-out **`relaxed`** mode (`"mode": "relaxed"`):
- `.brewbox/bin`, `.brewbox/sbin`, and `.brewbox/host-shims` are prepended to your existing `PATH` so both declared keg-only host formulas and ambient global Homebrew tools remain available.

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
brewbox global add git
brewbox global add jq --isolated
brewbox global list
brewbox global path
```

When `install`, `shell`, `shellenv`, `run`, `status`, or `doctor` runs in a project, global defaults are merged underneath the project's `brewbox.json` — project settings always take precedence.

## `Brewfile` Import & Export

Migrate an existing `Brewfile` into `brewbox.json` or export a `Brewfile` for teams using `brew bundle`:

```sh
# Import formulas from a Brewfile as host (default) or isolated packages
brewbox import Brewfile
brewbox import Brewfile --isolated

# Export brewbox.json packages to stdout or a file
brewbox export --brewfile
brewbox export --brewfile --output Brewfile
```

## Examples

Ready-to-copy manifests live under [`examples/`](examples/):

- [`examples/hybrid`](examples/hybrid): Default `strict` mode combining `host` (`git`, `ripgrep`) and opt-in relocatable `isolated` (`jq`) packages with `env` and `scripts.init_hook`.
- [`examples/node`](examples/node): Host `node@22` (keg-only versioned bottle exposed via `.brewbox/host-shims/`), `jq`, and `git` with zero source builds.
- [`examples/python`](examples/python): Host `python@3.12`, `ripgrep`, and `jq` auto-installed as prebuilt bottles via `brewbox install`.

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
