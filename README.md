[![CI](https://github.com/wyrd-company/gitpr/actions/workflows/ci.yml/badge.svg)](https://github.com/wyrd-company/gitpr/actions/workflows/ci.yml) [![Latest Release](https://img.shields.io/github/v/release/wyrd-company/gitpr)](https://github.com/wyrd-company/gitpr/releases/latest) [![Docs](https://img.shields.io/badge/docs-wyrd.foo-blue)](https://wyrd.foo/docs/gitpr/)

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/user/assets/logo-dark.svg">
    <img alt="gitpr" src="docs/user/assets/logo.svg" height="48" align="absmiddle">
  </picture>
  gitpr
</h1>

A simple local-only git worktree pull-request system for human/agent collaboration.

Review worktree branches as lightweight pull requests stored in Git refs under `refs/gitpr/`, with no server, remote or forge required.

![Creating, reviewing, commenting on, approving and merging a pull request in a local repository.](docs/user/assets/demo.gif)

Read the full documentation at [wyrd.foo/docs/gitpr](https://wyrd.foo/docs/gitpr/) or in [`docs/user/`](docs/user/overview.md).

## Features

- Store pull request metadata, review-event commit pins, thread-anchor pins and state indexes under `refs/gitpr/`, shared automatically across every linked worktree of a repository (separate clones can fetch `refs/gitpr/pr/<id>/*` explicitly; see [Export a review record as Markdown](docs/user/export-review-record.md)).
- Review a source branch against a local branch or an immutable lightweight or annotated Git tag.
- Append immutable `accepted` or `rejected` review events bound to one exact 40-character source-head and base-head commit pair, with live diff and interdiff summaries.
- Merge only when the latest event is accepted, live source and base heads match the reviewed basis, and history is a strict fast-forward.
- Anchor comment threads to file line ranges (remapped across unchanged lines and marked outdated when unmappable), add PR-level threads, resolve or reopen threads, and comment after merge or closure.
- Export any review record and its full history as self-contained Markdown without local machine paths, including records fetched from a remote without a source worktree.
- Browse open and closed records, details and live diffs in a keyboard-driven terminal UI that respects `NO_COLOR` and light or dark terminal themes.

## Install

Homebrew (macOS and Linux):

```sh
brew install wyrd-company/tools/gitpr
```

Go toolchain (Go 1.26+):

```sh
go install github.com/wyrd-company/gitpr/cmd/gitpr@latest
```

Prebuilt archives for macOS, Linux and Windows (`amd64` and `arm64`) with `SHA256SUMS` are published on [GitHub Releases](https://github.com/wyrd-company/gitpr/releases).

Build from source:

```sh
task build
./bin/gitpr --version
```

## Prerequisites

- [Git](https://git-scm.com/) installed and available on your `PATH`.

## Quickstart

Create a disposable repository with a feature worktree, review it, approve the exact commits reported by `gitpr review`, merge it and export the record as Markdown:

```sh
QUICKSTART_DIR=$(mktemp -d)
mkdir -p "$QUICKSTART_DIR/main" && cd "$QUICKSTART_DIR/main"
git init -b main
printf "hello\n" > app.txt && git add app.txt && git commit -m "Initial commit"
git worktree add -b feature/greeting "$QUICKSTART_DIR/feature"
cd "$QUICKSTART_DIR/feature"
printf "hello, world\n" > app.txt && git add app.txt && git commit -m "Update greeting"

gitpr create --title "Update greeting" --description "Make the greeting more specific."
PR_ID=$(gitpr list | awk 'NR==2 {print $1}')
REVIEW=$(gitpr review "$PR_ID")
printf '%s\n' "$REVIEW"
gitpr comment "$PR_ID" --file app.txt --line-start 1 --text "Looks clear."
SRC=$(printf '%s\n' "$REVIEW" | awk -F': ' '/source_head_sha:/ {print $2; exit}')
BASE=$(printf '%s\n' "$REVIEW" | awk -F': ' '/base_head_sha:/ {print $2; exit}')
gitpr approve "$PR_ID" --basis "$SRC:$BASE"
gitpr merge "$PR_ID"
gitpr export "$PR_ID"
cd / && rm -rf "$QUICKSTART_DIR"
```

Use `--description-file` and `--text-file` (or `-` for standard input) whenever a description or comment contains backticks, `$()`, quotes or multiple lines. Start the terminal UI with `gitpr tui`.

## Legacy records

A record without a `schema` field is a legacy snapshot from the prior model. gitpr does not read, list, mutate, merge, export or delete one: every command that takes its ID refuses and carries the commands below, and `gitpr list` skips it with a count.

There is no migration. Recreate in-flight work with `gitpr create` and remove the old record by hand. A legacy record is self-describing YAML behind plain Git refs, so no tool is needed to retrieve it.

Enumerate the legacy records in a repository:

```bash
for ref in $(git for-each-ref --format='%(refname)' 'refs/gitpr/pr/*/meta'); do
  git show "$ref:pr.yaml" | grep -q '^schema:' || echo "$ref"
done
```

Read one completely, and read how it reached its current state:

```bash
git show refs/gitpr/pr/<id>/meta:pr.yaml
git log --patch refs/gitpr/pr/<id>/meta
```

Export the record before removing it, if the evidence is not carried elsewhere:

```bash
git show refs/gitpr/pr/<id>/meta:pr.yaml > <id>.pr.yaml
```

Remove every ref belonging to one record. The first pattern is a prefix, not a glob, so it also reaches nested event and anchor pins:

```bash
git for-each-ref --format='%(refname)' \
  refs/gitpr/pr/<id> 'refs/gitpr/index/*/<id>' |
  while read -r ref; do git update-ref -d "$ref"; done
```

Removal is irreversible, and the commits the record pinned become collectable by Git.

## Credits

- [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss) for the terminal interface.
- [Cobra](https://github.com/spf13/cobra) for the command-line parser.
- [sourcegraph/go-diff](https://github.com/sourcegraph/go-diff) for unified diff hunk parsing.
- [oklog/ulid](https://github.com/oklog/ulid) for sortable review record identifiers.
- [Intentional](https://intentional.foo/) for versioning and release automation.
