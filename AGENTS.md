# gitpr

`gitpr` is a local Go CLI and TUI for reviewing Git worktree branches as lightweight pull requests. Review metadata, review-event commit pins, thread-anchor pins and state indexes live under `refs/gitpr/`, so every linked worktree of a repository shares the same records without a server or working-tree state directory; separate clones see records after explicitly fetching `refs/gitpr/` refs (see [Export a review record as Markdown](docs/user/export-review-record.md)).

## Why this exists

- Local branch reviews between humans and agents need auditable verdicts and discussion threads without requiring a remote forge or server.
- Pull request records must survive rebases and remediation rounds while guaranteeing that merge only ships commits that were actually reviewed and approved.

## Outcomes

- Every verdict appends an immutable review event naming one exact source-head, base-head and merge-base commit tuple.
- Approval and merge stay separate: merge requires a latest accepted event, unchanged live source and base heads, and strict fast-forward ancestry in one ref transaction.
- Comment threads remap across unchanged lines, mark outdated honestly when unmappable, and remain available after merge or closure.
- Exported review records can be read as self-contained Markdown without gitpr or Git plumbing, including from remote-fetched `refs/gitpr/pr/<id>/*` refs without a source worktree.

## Glossary

- [Legacy record](docs/terms/legacy-record.yml): A pre-schema-2 snapshot record without a `schema` field that gitpr refuses and documents raw-git recovery for.
- [Review basis](docs/terms/review-basis.yml): The exact 40-character source-head and base-head commit pair reported by `gitpr review` and supplied to verdicts and comments.
- [Review event](docs/terms/review-event.yml): An immutable accepted or rejected judgment appended to a review record for one exact commit pair.
- [Review record](docs/terms/review-record.yml): A schema-2 branch-based pull request stored under `refs/gitpr/pr/<id>/meta`.
- [Tag base](docs/terms/tag-base.yml): An immutable lightweight or annotated Git tag pinned as a review record's base instead of a branch.
- [Thread](docs/terms/thread.yml): An anchored or PR-level comment conversation with open or resolved status and outdated tracking.

## Orient

```tree
.
├── cmd/gitpr/     # CLI entry point, Cobra command definitions, and CLI/doc tests
├── docs/          # Brand assets, design records, terms, demo tapes, and docs/user/
├── internal/
│   ├── app/       # Service layer: create, edit, review, verdict, thread, export, merge, close
│   ├── gitutil/   # Git command wrappers, diff parsing, tag resolution, worktree checks
│   ├── model/     # Schema-2 review record, event, thread, closure and diff types
│   ├── store/     # Ref-backed persistence under refs/gitpr/ with atomic update-ref transactions
│   └── tui/       # Bubble Tea v2 list, detail, diff and picker views
└── scripts/       # Homebrew formula rendering and verification scripts
```

- Checks: `task check`. [CONTRIBUTING.md](CONTRIBUTING.md) has the rest.
- Never hand-edit `docs/user/reference.md` (regenerate with `task docs:generate`), `CHANGELOG.md`, `docs/user/CHANGELOG.md`, or `.intentional/release-model.json` (managed by Intentional).
- Files recorded in `.toha.json` come from the `intentional-release` release-chain template; update them through Toha rather than by hand.

## Thar be Dragons

- Every Cobra command that accepts a PR ID must set `prIDCommandAnnotation` and add a matching invocation to `idCommandInvocations` in `cmd/gitpr/main_test.go`, so legacy-record refusal stays enforced across the whole command surface.
- Go integration tests invoke `git commit` in temporary repositories; in environments with an operator-gated `git` shim, register the Git operator before running `task test` or `task check`.
- Keep the workflow name `CI` in `.github/workflows/ci.yml`: the release chain's `version.yml` matches that exact workflow name.
