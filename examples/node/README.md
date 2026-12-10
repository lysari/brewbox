# Node.js Example

Demonstrates isolating a versioned Homebrew formula (`node@22`) alongside `jq` in `.brewbox/`, while reusing `git` from the host Homebrew installation.

## Usage

```sh
cd examples/node
brewbox install
brewbox run check
brewbox run -- node -e "console.log(process.version, process.env.NODE_ENV)"
```
