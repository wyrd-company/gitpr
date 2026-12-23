---
product: gitpr
title: Export a review record as Markdown
order: 5
---

Export a review record and its full history as self-contained Markdown so anyone can read it in a GitHub issue, pull request or security advisory without running `gitpr` or Git plumbing.

## Export a local record

Pass the full ULID or a unique prefix to `gitpr export` and redirect standard output to a file:

```sh
gitpr export <pr-id> > review.md
```

The generated Markdown includes:

- Title, record ID, state, source branch, base branch (or tag ref, object SHA and peeled commit SHA) and timestamps.
- The PR description and any closure or merge provenance.
- Every review event in chronological order with its verdict, event ID, timestamp, full 40-character source head, base head, merge base and predecessor event ID.
- Every comment thread with its kind, resolution status, outdated flag, file anchor and heads, all comments with timestamps, heads and post-closure markers.
- A chronological record history derived from `refs/gitpr/pr/<id>/meta` commits (creation, title and description edits, comments, thread resolve/reopen and outdated transitions, verdicts, merge and closure).

Local machine paths stored on the record (`source_worktree_path` and `repository_root`) are omitted from the Markdown output.

## Export a record fetched from a remote

`gitpr export` reads only `refs/gitpr/` metadata and does not require a local branch or worktree for the pull request. It works in a fresh clone or inside a bare repository.

1. Fetch the record's refs from the remote, replacing `<pr-id>` with the record's full ID:

```sh
git fetch origin "refs/gitpr/pr/<pr-id>/*:refs/gitpr/pr/<pr-id>/*"
```

2. Run `gitpr export` from the clone or bare repository:

```sh
gitpr export <pr-id> > review.md
```

3. Verify the output contains the expected events, threads and history:

```sh
head -n 40 review.md
```

For flag details and refusal rules, see [Command reference](reference.md#gitpr-export).
