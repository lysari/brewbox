# Python Example

Demonstrates declaring `python@3.12` as a `host` package (its Homebrew bottle is not relocatable into a custom prefix without building from source) while isolating fast CLI tools (`ripgrep`, `jq`) inside `.brewbox/`.

## Prerequisites

Install `python@3.12` on host Homebrew if it is not already present:

```sh
brew install python@3.12
```

## Usage

```sh
cd examples/python
brewbox install
brewbox run check
brewbox run venv
```
