# tkctx

[![CI](https://github.com/exdial/tkctx/actions/workflows/ci.yml/badge.svg)](https://github.com/exdial/tkctx/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/exdial/tkctx)](https://github.com/exdial/tkctx/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/exdial/tkctx.svg)](https://pkg.go.dev/github.com/exdial/tkctx)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A minimal CLI that switches Kubernetes and Talos contexts together. It reads configuration files directly, so `kubectl` and `talosctl` are not required at runtime.

## Features

- Recursively discovers kubeconfig files under `~/.kube/`.
- Recursively discovers talosconfig files under `~/.talos/`.
- Switches matching Kubernetes and Talos contexts with one command.
- Makes contexts from nested files effective through the standard `~/.kube/config` and `~/.talos/config` files.
- Unsets the other platform when a cluster exists only in Kubernetes or Talos.
- Treats a Kubernetes context such as `admin@stable` as the cluster `stable` while preserving the qualified name in kubeconfig.
- Generates dynamic completion for Bash and Zsh.
- Updates configuration files atomically and preserves their permissions.

Kubernetes cache directories `~/.kube/cache/` and `~/.kube/http-cache/` are skipped.

## Installation

Prebuilt archives are published on the [GitHub Releases](https://github.com/exdial/tkctx/releases) page for:

- Linux (`amd64`, `arm64`);
- macOS / Darwin (`amd64`, `arm64`);
- Windows (`amd64`, `arm64`).

Every release includes `checksums.txt` for artifact verification. Linux and macOS binaries are packaged as `.tar.gz`; Windows binaries are packaged as `.zip`.

Go 1.26 or newer is required to install from source:

```bash
go install github.com/exdial/tkctx@latest
```

Or build the repository locally:

```bash
git clone https://github.com/exdial/tkctx.git
cd tkctx
go build -trimpath -o tkctx .
```
