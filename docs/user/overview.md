---
product: gitpr
title: Overview
order: 7
---

`gitpr` reviews worktree branches inside a local Git repository. Pull request metadata, review-event commit pins, thread-anchor pins and state indexes live under `refs/gitpr/`, so every linked worktree of a repository shares the same records without a server or working-tree state directory. Ordinary clones do not fetch `refs/gitpr/` by default; see [Export a review record as Markdown](export-review-record.md#export-a-record-fetched-from-a-remote) for fetching review refs into another clone.

![Terminal recording showing gitpr creating a pull request, inspecting it in the TUI, reviewing, commenting, approving and merging into main.](assets/demo.gif)

## Branch-based review model

A review record binds a source branch to a branch or immutable tag base. Branch bases follow live heads; tag bases preserve the full ref, tag object and peeled commit. The record stores no diff—`gitpr review` resolves the live heads and computes the diff when requested.

Because the record tracks the branch rather than freezing a one-time snapshot, rebases and remediation commits stay inside the same pull request instead of stranding the review behind a new record.

## Base selection

When `--base` is omitted on `gitpr create`, detection checks the saved repository default, then `refs/remotes/origin/HEAD` (retaining full branch paths such as `epic/current`), then local `main` or `master`. `gitpr` never infers a base from the commit a worktree branched from, and it refuses rather than guessing if a detected base does not exist locally. Successful creation against a branch saves that branch as the repository default; tag bases leave the default untouched.

## Separate approval and merge

Approve and reject append immutable review events. Each event names the exact 40-character source head, base head, merge base, verdict, timestamp and preceding event ID. Approval records a judgment without mutating the base branch, which allows verification-only reviews and avoids collisions with processes holding a lease on the base ref.

Merge is a separate atomic ref transaction requiring three conditions: the latest event is accepted, live source and base heads still equal the reviewed pair, and history is a strict fast-forward. Tag bases refuse merge and end through `integrated`, `superseded` or `abandoned` closure instead.

## Durable comment threads

Threads attach either to a file line range in a head pair or to the pull request as a whole. Anchored line ranges remap across unchanged content as commits arrive and mark themselves outdated when their lines change or disappear. Comments remain legal after merge or closure and carry a post-closure marker so late review responses stay attached to the record.

## Retention and export

Merged and closed records remain retained under `refs/gitpr/` together with their pinned event and anchor commits until an explicit `gitpr delete --force`. Every record uses a ULID (commands accept the full ID or a unique prefix). To share a record outside `gitpr`—for example in a security advisory or issue—run `gitpr export <pr-id>` to render the record and its history as standalone Markdown (see [Export a review record as Markdown](export-review-record.md)).

## Legacy records

A record without a `schema` field is a legacy snapshot from the prior model. `gitpr` refuses to read, list, mutate, merge, export or delete it, skips it with a count in `gitpr list`, and prints the raw Git commands to inspect and remove it (see [Review a worktree branch](usage.md#legacy-records)).

## Next steps

- Follow [Getting started](getting-started.md) for an end-to-end walkthrough in a disposable repository.
- Use [Review a worktree branch](usage.md) for everyday commands and [Command reference](reference.md) for every flag and refusal rule.
