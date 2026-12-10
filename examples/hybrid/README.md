# Hybrid Example (Strict Mode)

Demonstrates combining `isolated` packages (`jq`, `ripgrep`) with a `host` package (`git`) under `"mode": "strict"`, along with custom `env` variables and `scripts` (including `init_hook`).

In strict mode, `brewbox` strips global Homebrew bin directories from `PATH` and exposes only `.brewbox/bin`, `.brewbox/sbin`, `.brewbox/host-shims` (for declared `host` packages), and standard macOS system paths.

## Usage

```sh
cd examples/hybrid
brewbox install
brewbox run check
brewbox shell
```
