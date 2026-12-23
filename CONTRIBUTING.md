# Contributing to gitpr

## Reporting an issue

Open an issue at [wyrd-company/gitpr](https://github.com/wyrd-company/gitpr/issues). Describe what you did, what you expected and what happened, and include the output of `gitpr --version`.

## Setting up

Open the repository in its dev container, or install Go 1.26+, [Task](https://taskfile.dev), [rumdl](https://rumdl.dev), [ryl](https://github.com/owenlamont/ryl) and [Lefthook](https://lefthook.dev). Install the Git hooks once:

```sh
lefthook install
```

Run `task` to list every repository task.

## Making a change

Branch from `main`, unless the work belongs to an epic branch. Write commits as [Conventional Commits](https://www.conventionalcommits.org), which the `commit-msg` hook validates through `task lint:commit-msg`.

Versions and changelogs are managed with [Intentional](https://intentional.foo/). For any user-visible change, commit a change intent alongside the code or docs change:

```sh
intentional add --release-unit gitpr:minor --message "Summarize the user-visible change."
```

Use `gitpr-docs` for documentation-only changes under `docs/user/`. Inspect pending intents and computed versions with `intentional status`.

Open a pull request targeting `main` explaining why the change is needed and how you verified it. Changes require an independent review before merge.

## Checking a change

Run everything CI checks before pushing:

```sh
task check
```

Useful focused tasks:

- `task lint` checks Go formatting, `go vet`, documentation freshness and links, Markdown (`rumdl`) and YAML (`ryl`).
- `task format` rewrites Go, Markdown and YAML files to the repository's formatting.
- `task test` runs the full Go test suite (`go test -tags=test ./...`). Run a single test with `go test -tags=test ./internal/app -run <TestName>`.
- `task build` builds `./bin/gitpr`.
- `task docs:generate` regenerates `docs/user/reference.md` from the CLI command definitions; `task docs:check` checks for drift, broken links and unused declared assets.
- `task demo` re-records the VHS terminal demos under `docs/user/assets/`.
- `task release:check` validates `.goreleaser.yaml` and the Homebrew formula scripts; `task release:snapshot` builds snapshot binaries into `./dist`.
- `task uat:setup` creates a disposable repository and feature worktree under `.tmp/uat` for manual acceptance checks (`task uat:clean` removes it).

## Releases and documentation publishing

When `CI` succeeds on a push to `main` with pending intents, the **Version** workflow applies them, commits the release version, tags the release units and starts the **Release** workflow. GoReleaser builds each platform binary, native runners smoke-test the archives, the chain publishes the GitHub Release and updates `wyrd-company/homebrew-tools`, and **Publish to wyrd.foo** publishes `docs/user/` from the release unit tag.

To recover a failed release, open its **Release** run under **Actions** and choose **Re-run failed jobs**. To abandon an in-flight release, run **Abandon release** on the default branch and supply the release tag.
