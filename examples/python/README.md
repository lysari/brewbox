# Python Example

Demonstrates declaring `python@3.12`, `ripgrep`, and `jq` using the default `host` source and `strict` mode. `brewbox install` auto-installs any missing prebuilt bottles (`--force-bottle`, zero source compiles) and exposes them through `.brewbox/host-shims/` — no manual `brew install` prerequisite is needed.

## Usage

```sh
cd examples/python
brewbox install
brewbox run check
brewbox run venv
```
