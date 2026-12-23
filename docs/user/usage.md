---
product: gitpr
title: Review a worktree branch
order: 3
---

This guide covers day-to-day review tasks in `gitpr`: creating and editing pull requests, inspecting live diffs and compact summaries, managing comment threads, recording verdicts, merging, closing and using the terminal UI. For a guided first run, follow [Getting started](getting-started.md); for why the review model works this way, read [Overview](overview.md); for every flag and refusal rule, see [Command reference](reference.md).

![Terminal recording showing gitpr creating a pull request, browsing the TUI and diff view, running review, commenting, approving and merging into main.](assets/demo.gif)

The recording walks through creating a pull request in a feature worktree, browsing it in `gitpr tui`, inspecting its live review report, commenting on a line, approving the exact source and base heads and merging the branch into `main`.

## Create a pull request

Run `gitpr create` inside the source worktree (or pass `--worktree <path>`):

```sh
gitpr create --title "Improve validation" --description "Adds boundary checks"
```

Pass `--base <branch>` when targeting a branch other than the repository default (for example, an epic branch):

```sh
gitpr create --base epic/current --title "Improve validation"
```

If automatic base detection names a local branch that does not exist, `gitpr create` refuses without writing anything; retry with `--base <branch>`. See [Overview](overview.md#base-selection) for the detection order.

## Pass multiline or shell-sensitive descriptions

Use `--description-file <path>` (or `-` for standard input) whenever a description includes backticks, `$()`, mixed quotes or multiple lines. It reads bytes verbatim without shell expansion or trimming and is mutually exclusive with `--description`:

```sh
gitpr create --title "Improve validation" --description-file description.txt
cat description.txt | gitpr create --title "Improve validation" --description-file -
```

Update the title or description on an open PR with `gitpr edit`:

```sh
gitpr edit <pr-id> --title "Corrected title"
gitpr edit <pr-id> --description-file description.txt
```

## Review changes and check summaries

Inspect the live basis, diff, containment, latest event, interdiff and remapped threads:

```sh
gitpr review <pr-id>
```

Check live heads, containment, latest verdict, thread statuses and fixed interdiff file counts without diff patches or comment bodies:

```sh
gitpr review <pr-id> --summary
```

Neither mode writes to the repository.

## Add, reply to and resolve comments

Create an anchored thread, a PR-level thread or a reply, and toggle resolution:

```sh
gitpr comment <pr-id> --file internal/example.go --line-start 20 --line-end 24 --side new --text "Handle the empty value here."
gitpr comment <pr-id> --pr-level --text "Ready for another review."
gitpr comment <pr-id> --thread <thread-id> --text "Addressed."
gitpr resolve <pr-id> <thread-id>
gitpr reopen <pr-id> <thread-id>
gitpr comments <pr-id>
```

Use `--text-file <path>` or `--text-file -` for multiline comments or text containing backticks, `$()` or mixed quotes:

```sh
gitpr comment <pr-id> --pr-level --text-file comment.txt
gitpr comment <pr-id> --thread <thread-id> --text-file - <<'COMMENT'
Keep `value` and $(expression) literal.

  Preserve this indentation.
COMMENT
```

Pass `--basis <source-head>:<base-head>` (or `--source-head` and `--base-head`) to anchor against explicit commits instead of live heads. Comments remain legal after merge or closure and carry a post-closure marker.

## Approve, reject and merge

Record a verdict using the exact 40-character commit IDs printed by `gitpr review`:

```sh
gitpr approve <pr-id> --basis <source-head>:<base-head>
gitpr reject <pr-id> --basis <source-head>:<base-head>
```

Merge once the latest event is accepted, both live heads still match and history is a strict fast-forward:

```sh
gitpr merge <pr-id>
gitpr merge <pr-id> --cleanup
```

`--cleanup` removes the recorded source worktree and source branch after the merge succeeds. If a post-merge base-worktree refresh or cleanup fails, `gitpr` exits `1` and prints a repair command while keeping the completed merge.

## Close or delete a record

Close an open PR without modifying branches or worktrees:

```sh
gitpr close <pr-id> --reason abandoned --note "Not proceeding"
gitpr close <pr-id> --reason superseded --superseded-by <replacement-id>
gitpr close <pr-id> --reason integrated --destination main --commit <landed-commit-sha>
```

Preview and permanently remove a record and its pinned refs only when you no longer need retention:

```sh
gitpr delete <pr-id>
gitpr delete <pr-id> --force
```

To review changes against an immutable tag instead of a branch, follow [Review against an immutable tag](review-against-a-tag.md). To produce a standalone Markdown document from a review record, follow [Export a review record as Markdown](export-review-record.md).

## Browse records in the TUI

Launch the read-only terminal interface:

```sh
gitpr tui
```

Use `j`/`k` to move, `Enter` to open detail, `a` to toggle between open and all records, `d` to load the live diff and remapped threads, `PgUp`/`PgDn` and `g`/`G` to navigate the diff, `R` to refresh, `Esc` to go back and `q` to quit. `gitpr show` and `gitpr comments` open an interactive picker when invoked without a PR ID.

The TUI and picker adapt to the terminal background and honour `NO_COLOR`. On terminals without background queries, set `COLORFGBG` (for example `15;0` for dark or `0;15` for light).

## Legacy records

A record without a `schema` field is a legacy snapshot from the prior model. gitpr does not read, list, mutate, merge, export or delete one: every command that takes its ID refuses and carries the commands below, and `gitpr list` skips it with a count.

There is no migration. Recreate in-flight work with `gitpr create` and remove the old record by hand. A legacy record is self-describing YAML behind plain Git refs, so no tool is needed to retrieve it.

List the legacy records in a repository:

```bash
for ref in $(git for-each-ref --format='%(refname)' 'refs/gitpr/pr/*/meta'); do
  git show "$ref:pr.yaml" | grep -q '^schema:' || echo "$ref"
done
```

Read one, read its history, and export it before removal:

```bash
git show refs/gitpr/pr/<id>/meta:pr.yaml
git log --patch refs/gitpr/pr/<id>/meta
git show refs/gitpr/pr/<id>/meta:pr.yaml > <id>.pr.yaml
```

Remove every ref belonging to one record. The first pattern is a prefix, not a glob, so it also reaches nested event and anchor pins:

```bash
git for-each-ref --format='%(refname)' \
  refs/gitpr/pr/<id> 'refs/gitpr/index/*/<id>' |
  while read -r ref; do git update-ref -d "$ref"; done
```

Removal is irreversible, and the commits the record pinned become collectable by Git.
