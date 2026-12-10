# Node.js Example

Demonstrates declaring a keg-only versioned Homebrew formula (`node@22`) alongside `jq` and `git` using the default `host` source and `strict` mode. `brewbox install` auto-installs any missing prebuilt bottles (`--force-bottle`, zero source compiles) and exposes `node`, `npm`, `jq`, and `git` through `.brewbox/host-shims/`.

## Usage

```sh
cd examples/node
brewbox install
brewbox run check
brewbox run -- node -e "console.log(process.version, process.env.NODE_ENV)"
```
