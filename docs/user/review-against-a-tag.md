---
product: gitpr
title: Review against an immutable tag
order: 6
---

Create a review against a lightweight or annotated Git tag when you need to audit changes relative to a release tag rather than a moving branch.

## 1. Create the tag-based review record

Use `refs/tags/<name>` to select a tag explicitly (unqualified names prefer a branch when both exist):

```sh
gitpr create --title "Release review" --base refs/tags/1.2.3
```

Creating a tag-based PR does not overwrite the repository's saved default base branch. The source must remain a branch.

## 2. Review and record a verdict

Inspect the live review basis and approve or reject the reported heads:

```sh
gitpr review <pr-id>
gitpr approve <pr-id> --basis <source-head>:<base-head>
```

`gitpr review` reports `base_tag.ref`, `base_tag.object_sha` and `base_tag.commit_sha`, and sets `basis.base_head_sha` to the peeled commit. Both `approve` and `reject` verify that the tag ref and tag object are unchanged—replacing an annotation on the same commit counts as drift and refuses the verdict.

## 3. Close after external integration

`gitpr merge` refuses tag bases (including with `--cleanup`) because tags are never integration destinations. Once the reviewed commits are integrated or verified externally, close the record with evidence:

```sh
gitpr close <pr-id> --reason integrated --destination main --commit <landed-commit-sha>
```

You can also pass `--patch-id <id>`, or close the record as `abandoned` or `superseded`. To inspect the full command flags and refusal rules, see [Command reference](reference.md#gitpr-create).
