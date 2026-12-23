---
product: gitpr
title: Installation
order: 2
install: true
---

`gitpr` is a single Go binary that invokes the `git` CLI at runtime. Install Git and ensure `git` is available on your `PATH`, then choose one of the `gitpr` install methods below.

## Prerequisites

- [Git](https://git-scm.com/) installed and available on your `PATH`.

## Homebrew

Install from the `wyrd-company/tools` tap on macOS or Linux:

```sh
brew tap wyrd-company/tools
brew install gitpr
```

Upgrade later with:

```sh
brew upgrade gitpr
```

## Go install

Requires Go 1.26 or newer. Install the latest tagged release into `$(go env GOPATH)/bin`:

```sh
go install github.com/wyrd-company/gitpr/cmd/gitpr@latest
```

Make sure that directory is on your `PATH`. Binaries installed this way report `dev` for `gitpr --version` because release versions are stamped by the release build.

## Prebuilt release binaries

Each tagged release publishes archives on [GitHub Releases](https://github.com/wyrd-company/gitpr/releases) for macOS, Linux and Windows on `amd64` and `arm64`. macOS and Linux ship as `tar.gz`; Windows ships as `zip`.

Every release includes a checksum file named `SHA256SUMS` (releases from 0.5.0 onward) or `checksums.txt` (releases through 0.4.2), listing `<sha256>  <archive name>` on each line.

1. Download the archive for your OS and architecture alongside `SHA256SUMS`.
2. Verify the archive checksum:

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

3. Extract the archive and place `gitpr` on your `PATH`, replacing `<version>`, `<os>` and `<arch>` with the release values:

```sh
tar -xzf gitpr_<version>_<os>_<arch>.tar.gz
mv gitpr ~/.local/bin/
```

## Build from source

Requires Go 1.26 or newer and [Task](https://taskfile.dev). Install [`tagver`](https://github.com/wyrd-company/tagver) as well if you want `task build` to stamp the tagged version instead of `dev`.

```sh
git clone https://github.com/wyrd-company/gitpr.git
cd gitpr
task build
./bin/gitpr --version
```

To build directly without Task:

```sh
go build -o ./bin/gitpr ./cmd/gitpr
./bin/gitpr --version
```

## Verify

Check that both `git` and `gitpr` run on your `PATH`:

```sh
git --version
gitpr --version
```
