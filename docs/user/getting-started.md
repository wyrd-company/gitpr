---
product: gitpr
title: Getting started
order: 1
---

In this tutorial we create a disposable Git repository with a feature worktree, open a local pull request, inspect its review basis, leave and resolve a comment thread, approve the exact commits we reviewed, merge the branch into `main` and export the review record as Markdown.

![Terminal recording showing gitpr creating a pull request in a feature worktree, browsing it in the TUI, running review, adding an anchored comment, approving the exact commit basis, merging into main and listing the merged record.](assets/demo.gif)

In the recording, a developer commits a change in a linked feature worktree, opens a review record with `gitpr create`, inspects the record and live diff in `gitpr tui`, runs `gitpr review`, leaves an anchored comment, approves the reported head pair, merges the branch into `main` and verifies the merged state and Git log.

## 1. Create a disposable repository and feature worktree

We start by allocating a fresh temporary directory containing a `main` branch and a linked feature worktree. Make sure `git` and `gitpr` are on your `PATH` first (see [Installation](install.md)).

```sh
TUTORIAL_DIR=$(mktemp -d)
mkdir -p "$TUTORIAL_DIR/main"
cd "$TUTORIAL_DIR/main"
git init -b main
printf "recipe app\n" > notes.txt
git add notes.txt
git commit -m "Initial notes"
git worktree add -b feature/prep-step "$TUTORIAL_DIR/feature"
cd "$TUTORIAL_DIR/feature"
printf "Step: preheat oven\n" >> notes.txt
git add notes.txt
git commit -m "Add prep step"
```

We now have `main` at the initial commit and `feature/prep-step` one commit ahead in `"$TUTORIAL_DIR/feature"`.

## 2. Create the review record

From the feature worktree, we create a review record against `main`:

```sh
gitpr create --title "Add prep step" --description "Document the oven preheat step."
```

Expected output:

```text
Created PR 01J... at refs/gitpr/pr/01J.../meta
```

Save the PR ID in a shell variable so we can reuse it in the remaining steps:

```sh
PR_ID=$(gitpr list | awk 'NR==2 {print $1}')
echo "$PR_ID"
```

`gitpr` stores the record under `refs/gitpr/` inside the Git repository, so every linked worktree of that repository sees it immediately. See [Overview](overview.md) for how ref storage works.

## 3. Inspect the live review basis

Now we run `gitpr review` and save its output so our approval later names the exact commits we actually inspected:

```sh
REVIEW=$(gitpr review "$PR_ID")
printf '%s\n' "$REVIEW"
```

Expected output (hashes vary):

```yaml
id: 01J...
source_branch: feature/prep-step
base_branch: main
basis:
  source_head_sha: <40-char-source-sha>
  base_head_sha: <40-char-base-sha>
  source_branch_missing: false
  base_branch_missing: false
  merge_base_sha: <40-char-base-sha>
  base_contained: true
diff:
  - old_path: notes.txt
    new_path: notes.txt
    status: modified
...
verdict_hint: gitpr approve 01J... --source-head <source-sha> --base-head <base-sha>
```

Notice `verdict_hint`: every verdict names the exact 40-character source and base commit IDs reported by this review.

## 4. Leave and resolve a comment thread

Now we anchor a comment to line 2 of `notes.txt`:

```sh
gitpr comment "$PR_ID" --file notes.txt --line-start 2 --text "Looks clear."
```

Expected output:

```text
Saved comment in thread 01J... on PR 01J...
```

Capture the thread ID from `gitpr comments` and resolve the thread:

```sh
THREAD_ID=$(gitpr comments "$PR_ID" | awk '/- id:/ {print $3; exit}')
gitpr resolve "$PR_ID" "$THREAD_ID"
```

Expected output:

```text
Resolve thread 01J... on PR 01J...
```

## 5. Approve the exact reviewed heads

Next we extract `source_head_sha` and `base_head_sha` from the saved `$REVIEW` output—not from the live branch tips—and pass that pair to `gitpr approve`. If either branch moved after step 3, `gitpr approve` refuses until we review again:

```sh
SRC=$(printf '%s\n' "$REVIEW" | awk -F': ' '/source_head_sha:/ {print $2; exit}')
BASE=$(printf '%s\n' "$REVIEW" | awk -F': ' '/base_head_sha:/ {print $2; exit}')
gitpr approve "$PR_ID" --basis "$SRC:$BASE"
```

Expected output:

```text
Approved PR 01J... at refs/gitpr/pr/01J.../meta
```

Approval writes an immutable review event without changing `main`.

## 6. Merge and verify the result

Now we switch to the `main` worktree and merge the approved pull request:

```sh
cd "$TUTORIAL_DIR/main"
gitpr merge "$PR_ID"
```

Expected output:

```text
Merged PR 01J... into main at refs/gitpr/pr/01J.../meta
Source worktree kept.
```

Confirm that `main` fast-forwarded to the reviewed feature commit and that the record is retained in `merged` state:

```sh
gitpr list --state merged
git log --oneline -2
```

## 7. Export the review record as Markdown

Finally, we export the full review record and its history as readable Markdown:

```sh
gitpr export "$PR_ID"
```

The output contains the title, description, source and base branches, the accepted review event with its full commit SHAs and timestamp, the resolved comment thread with its anchor and a chronological record history, with no local machine paths.

Leave the temporary directory before removing only the directory we allocated:

```sh
cd /
rm -rf "$TUTORIAL_DIR"
```

## What we built and where to go next

We walked a branch through the full `gitpr` lifecycle: create, review, comment, resolve, approve, merge and Markdown export. Next:

- Follow [Review a worktree branch](usage.md) for daily tasks including `--description-file`, `--text-file`, `--summary`, rejections, closure and the TUI.
- Follow [Export a review record as Markdown](export-review-record.md) to export records fetched from a remote without a source worktree.
- Read [Overview](overview.md) to understand the branch-based review model and ref layout.
- Look up every command, flag and refusal rule in [Command reference](reference.md).
