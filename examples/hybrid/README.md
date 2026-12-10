# Hybrid Example (Strict Mode)

Demonstrates combining default `host` packages (`git`, `ripgrep`) with an opt-in relocatable `isolated` package (`jq`) under `"mode": "strict"` (the default), along with custom `env` variables and `scripts` (including `init_hook`).

`brewbox install` auto-installs missing host packages as prebuilt bottles (`--force-bottle`), installs `jq` into `.brewbox/`, strips global Homebrew bin directories from `PATH`, and exposes only `.brewbox/bin`, `.brewbox/sbin`, `.brewbox/host-shims` (for declared `host` packages), and standard macOS system paths.

## Usage

```sh
cd examples/hybrid
brewbox install
brewbox run check
brewbox shell
```
