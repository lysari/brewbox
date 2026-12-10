# brewbox: Project Roadmaps

> **Note:** This repository is currently a clone of `Homebrew/brew`. Before starting Phase 1, decide whether `brewbox` will live as a **standalone CLI wrapper** in a fresh repository or as a **Homebrew fork / external command** (`brew box`) built on top of this codebase.

---

## 1. Architecture Options (Phase 0 Decision)

Homebrew derives `HOMEBREW_PREFIX` from the location of `bin/brew` and builds precompiled bottles for default prefixes (`/opt/homebrew`, `/usr/local`, `/home/linuxbrew/.linuxbrew`). How `brewbox` handles isolation shapes every later milestone.

| Approach | How It Works | Pros | Cons |
| :--- | :--- | :--- | :--- |
| **A. Standalone CLI + Project Prefix** *(opt-in via `--isolated`)* | Standalone CLI bootstraps a local `brew` inside `.brewbox/`, sharing global `HOMEBREW_CACHE`. | Full per-project prefix isolation for relocatable formulas. | Non-relocatable bottles require compiling from source inside `.brewbox/` (guarded by `--allow-source-build`). |
| **B. Shared Host Store + Project Symlink Farm** *(current default)* | Packages install as prebuilt bottles (`--force-bottle`) into host Homebrew (`/opt/homebrew` or `/usr/local`), and `.brewbox/host-shims/` symlinks only declared packages in default `strict` `PATH` mode. | Instant bottle-only installs; zero source compiles; keg-only versioned formulas (e.g. `node@22`, `python@3.12`) coexist cleanly. | Shared unversioned host formulas follow one active version on host Homebrew unless pinned or opted into `--isolated`. |
| **C. Homebrew Fork / External Command** | Extend `Homebrew/brew` directly (or ship a `brew-box` external command) with native project-prefix and lockfile hooks. | Deep access to Formula/Bottle/Tap internals in Ruby. | Ongoing upstream rebases if forked; heavier contribution surface. |

**Current architecture:** `brewbox` uses **Option B (Shared Host Store + Project Symlink Farm)** as the default (`"source": "host"` + `"mode": "strict"`), auto-installing missing host packages via `--force-bottle` and exposing only declared binaries through `.brewbox/host-shims/`. Opt-in isolated `.brewbox/` prefixes (Option A) remain supported via `--isolated` for relocatable formulas, with non-relocatable formulas hard-blocked unless `--allow-source-build` is explicitly passed.

---

## 2. Phased Delivery Roadmap (Milestones)

```mermaid
flowchart LR
    P0["Phase 0: Architecture & Spike"] --> P1["v0.1: MVP (Core Loop)"]
    P1 --> P2["v0.2: Hybrid Strictness & DX"]
    P2 --> P3["v0.3: Reproducibility & Locking"]
    P3 --> P4["v1.0: Ecosystem & Cross-Platform"]
```

### Phase 0: Architecture & Feasibility Spike (1-2 weeks)
Validate the hardest Homebrew constraints before writing the full CLI.
- **Deliverables:**
  - Decide repo strategy (standalone repo vs `Homebrew/brew` fork/external command).
  - Spike `.brewbox/` prefix bootstrap on Apple Silicon macOS (and Linuxbrew if available) with shared `HOMEBREW_CACHE`.
  - Measure bottle relocation behaviour on 10 representative packages (e.g. `jq`, `ripgrep`, `node@22`, `python@3.12`, `git`, `openssl`).
  - Finalise `brewbox.json` v1 schema.
- **Exit Criteria:** A working prototype script that installs an isolated package into `.brewbox/` and runs it in a subshell without touching the host Homebrew prefix.

---

### v0.1: MVP - Core Project Isolation & Hybrid Mode (2-4 weeks)
Deliver the minimal usable loop described in the project draft.

- **Commands:**
  - `brewbox init`: Create `brewbox.json`, initialise `.brewbox/`, update `.gitignore` with `.brewbox/`.
  - `brewbox add <pkg> [--isolated|--host] [--version <v>]`: Update `brewbox.json` and install (or verify host presence).
  - `brewbox remove <pkg>`: Remove from `brewbox.json` and uninstall from `.brewbox/` if isolated.
  - `brewbox install`: Reconcile `.brewbox/` against `brewbox.json` and verify all `host` packages exist on the system.
  - `brewbox shell`: Spawn an interactive subshell (`$SHELL`) with `.brewbox/bin` and `.brewbox/sbin` prepended to `PATH` and a subtle prompt indicator (`[brewbox]`).
  - `brewbox run -- <cmd>`: Execute a single command inside the project environment without entering an interactive shell.
- **Core Capabilities:**
  - Shared download cache (`HOMEBREW_CACHE`) across projects to avoid redundant downloads.
  - Clear validation errors when a `host` package is missing (e.g. actionable `brew install <pkg>` hint).
  - Basic macOS (Apple Silicon & Intel) and Linuxbrew detection.
- **Exit Criteria:** A developer can clone a repo with `brewbox.json`, run `brewbox install` and `brewbox shell` and use both isolated and host tools reliably.

---

### v0.2: Hybrid Strictness & Developer Experience (3-4 weeks)
Tighten isolation guarantees and make daily usage ergonomic.

- **Strict vs Relaxed Hybrid Mode:**
  - Add `"mode": "strict" | "relaxed"` in `brewbox.json`.
  - In **strict** mode, generate `.brewbox/host-shims/` containing symlinks *only* for packages declared with `"source": "host"`, preventing undeclared global Homebrew packages from silently leaking into the project.
- **Environment & Lifecycle:**
  - `env` block in `brewbox.json` for project environment variables.
  - `scripts` block (e.g. `init_hook` on shell entry, `brewbox run test`).
  - `brewbox status` / `brewbox doctor`: Inspect active prefix, missing host tools, drifted packages and non-relocatable bottle warnings.
  - `brewbox clean` / `brewbox gc`: Prune unused `.brewbox/` Cellar entries or reset the prefix cleanly.
- **UX Polish:**
  - Shell completions (zsh, bash, fish).
  - Helpful warnings when a package requires building from source in a non-default prefix (with an option to switch it to `host`).

---

### v0.3: Reproducibility, Pinning & Lockfiles (4-6 weeks)
Move from "convenient isolation" to repeatable team and CI environments.

- **Version Pinning:**
  - Automatic mapping to versioned formulas where available (e.g. `node` + `"version": "22"` -> `node@22`).
  - Local tap extraction (`brewbox pin <pkg>@<version>`) for exact historical formula versions backed by `.brewbox/tap/`.
- **Lockfile (`brewbox.lock`):**
  - Record exact resolved formula versions, tap commit SHAs, bottle URLs and SHA-256 checksums per platform (`arm64_sequoia`, `x86_64_linux`, etc.).
  - `brewbox install --frozen`: Fail if `brewbox.lock` is out of sync with `brewbox.json` (CI-ready).
  - `brewbox update [pkg]`: Upgrade unlocked packages and refresh `brewbox.lock`.
- **Integrity:**
  - Verify bottle and critical binary checksums against `brewbox.lock` before activation.

---

### v1.0: Ecosystem, Integrations & Cross-Platform (4-6 weeks)
Make `brewbox` fit naturally into real developer workflows.

- **Integrations:**
  - `direnv` integration (`brewbox generate direnv` -> `.envrc` using `eval "$(brewbox shellenv)"`).
  - `brewbox global`: User-wide defaults (`~/.config/brewbox/brewbox.json`) merged as a fallback layer.
  - `Brewfile` import/export (`brewbox import Brewfile`, `brewbox export --brewfile`).
  - CI GitHub Action (`setup-brewbox`) with prefix and cache restoration.
- **Platform Support:**
  - Full macOS (arm64/x86_64), Linux (Linuxbrew) and Windows via WSL2.
- **Distribution:**
  - Distribute `brewbox` itself via its own Homebrew tap (`brew install <org>/tap/brewbox`).
  - Comprehensive documentation, examples (`examples/node`, `examples/python`, `examples/hybrid`) and automated integration tests.

---

## 3. Workstream Roadmap (Parallel Tracks)

If you prefer planning by area of the codebase rather than strictly sequential releases:

| Workstream | v0.1 (MVP) | v0.2 (DX & Strictness) | v0.3 (Reproducibility) | v1.0 (Ecosystem) |
| :--- | :--- | :--- | :--- | :--- |
| **CLI & Config** | `init`, `add`, `remove`, `install`, `shell`, `run`; `brewbox.json` v1 | `status`, `doctor`, `clean`, `env`, `scripts`, shell completions | `update`, `pin`, `--frozen`, `brewbox.lock` | `global`, `shellenv`, `import`/`export`, Homebrew tap release |
| **Isolation Engine** | Project `.brewbox/` prefix + shared `HOMEBREW_CACHE` | Strict host-shim directory; source-build detection | Local pinned tap + bottle verification | Multi-arch lock resolution; WSL2 hardening |
| **Testing & CI** | Unit tests for config parsing & `PATH` assembly | Integration tests on macOS + Linux | Lockfile determinism & checksum tests | End-to-end CI matrix + `setup-brewbox` action |
| **Docs & Examples** | README quickstart + 1 example | Troubleshooting & strict-mode guide | Pinning & CI guide | Full docs site + language templates |

---

## 4. Key Technical Risks & Mitigations

- **Bottle Relocation & Source Builds:** Installing into a non-default prefix (`.brewbox/`) causes Homebrew to compile non-relocatable formulas from source, which can take minutes or fail without build tools. Detect non-relocatable bottles upfront during `brewbox add`, warn the user clearly and suggest `--host` when appropriate. Share `HOMEBREW_CACHE` globally.
- **Formula Version Pinning Limits:** Homebrew core does not retain arbitrary old versions of most formulas. Support versioned formulas (`node@22`) first in v0.1, defer arbitrary exact pinning (via extracted local taps or formula snapshots) to v0.3 and document clearly what Homebrew can and cannot pin natively.
- **Host `PATH` Leakage:** Simply prepending `.brewbox/bin` to `PATH` still exposes every global Homebrew package. Solve this in v0.2 with an opt-in strict mode using a curated host-shim directory.
- **Disk Usage Per Project:** Full `.brewbox/` prefixes duplicate dependencies (like `openssl`, `icu4c`) across repos. Mitigate with shared `HOMEBREW_CACHE`, `brewbox clean` and eventually exploring hardlinked/shared store layouts.
- **Nested Shells & Env Hygiene:** Track `BREWBOX_ACTIVE` and `BREWBOX_ROOT` so `brewbox shell` avoids stacking duplicate `PATH` entries and cleanly restores the prompt on exit.
