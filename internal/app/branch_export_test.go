package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyrd-company/gitpr/internal/model"
	"github.com/wyrd-company/gitpr/internal/store"
)

func TestFormatRecordMarkdownCoversFullLifecycleWithoutLocalPaths(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	comment1Time := created.Add(5 * time.Minute)
	rejectTime := created.Add(10 * time.Minute)
	editTime := created.Add(15 * time.Minute)
	replyTime := created.Add(20 * time.Minute)
	resolveTime := created.Add(25 * time.Minute)
	acceptTime := created.Add(30 * time.Minute)
	mergeTime := created.Add(35 * time.Minute)
	postClosureTime := created.Add(40 * time.Minute)

	const (
		sourceHead1 = "1111111111111111111111111111111111111111"
		sourceHead2 = "2222222222222222222222222222222222222222"
		baseHead    = "3333333333333333333333333333333333333333"
		mergeBase   = "4444444444444444444444444444444444444444"
		secretWT    = "/private/tmp/local-machine-worktree-secret"
		secretRoot  = "/Users/alice/local-machine-repo-root-secret"
	)

	rev1 := model.PR2{
		Schema:             2,
		ID:                 "01JEXPORTTEST0000000000001",
		Title:              "Fix advisory boundary check",
		SourceBranch:       "fix/advisory",
		SourceWorktreePath: secretWT,
		BaseBranch:         "main",
		RepositoryRoot:     secretRoot,
		Description:        "Initial description.",
		State:              model.PRStateOpen,
		CreatedAt:          created,
		UpdatedAt:          created,
	}

	thread1 := model.Thread{
		ID:     "01THREADANCHORED0000000001",
		Kind:   model.ThreadAnchored,
		Status: model.ThreadOpen,
		Anchor: &model.ThreadAnchor{
			SourceHeadSHA: sourceHead1,
			BaseHeadSHA:   baseHead,
			File:          "internal/auth/check.go",
			Side:          model.DiffSideSource,
			LineStart:     42,
			LineEnd:       45,
		},
		Comments: []model.ThreadComment{
			{
				Body:          "Reject empty issuer here.",
				Timestamp:     comment1Time,
				SourceHeadSHA: sourceHead1,
				BaseHeadSHA:   baseHead,
			},
		},
	}

	rev2 := rev1
	rev2.Threads = []model.Thread{thread1}
	rev2.UpdatedAt = comment1Time

	ev1 := model.ReviewEvent{
		ID:            "01EVENTREJECT0000000000001",
		SourceHeadSHA: sourceHead1,
		BaseHeadSHA:   baseHead,
		MergeBaseSHA:  mergeBase,
		Verdict:       model.VerdictRejected,
		Timestamp:     rejectTime,
	}
	rev3 := rev2
	rev3.Events = []model.ReviewEvent{ev1}
	rev3.UpdatedAt = rejectTime

	rev4 := rev3
	rev4.Title = "Fix advisory boundary check (v2)"
	rev4.Description = "Enforce non-empty issuer.\n\nIncludes regression test."
	rev4.UpdatedAt = editTime

	thread1Replied := thread1
	thread1Replied.Comments = append(append([]model.ThreadComment(nil), thread1.Comments...), model.ThreadComment{
		Body:          "Added check and unit test.",
		Timestamp:     replyTime,
		SourceHeadSHA: sourceHead2,
		BaseHeadSHA:   baseHead,
	})
	rev5 := rev4
	rev5.Threads = []model.Thread{thread1Replied}
	rev5.UpdatedAt = replyTime

	thread1Resolved := thread1Replied
	thread1Resolved.Status = model.ThreadResolved
	rev6 := rev5
	rev6.Threads = []model.Thread{thread1Resolved}
	rev6.UpdatedAt = resolveTime

	ev2 := model.ReviewEvent{
		ID:                 "01EVENTACCEPT0000000000002",
		SourceHeadSHA:      sourceHead2,
		BaseHeadSHA:        baseHead,
		MergeBaseSHA:       mergeBase,
		Verdict:            model.VerdictAccepted,
		Timestamp:          acceptTime,
		PredecessorEventID: ev1.ID,
	}
	rev7 := rev6
	rev7.Events = []model.ReviewEvent{ev1, ev2}
	rev7.UpdatedAt = acceptTime

	rev8 := rev7
	rev8.State = model.PRStateMerged
	rev8.MergedAt = &mergeTime
	rev8.MergedEventID = ev2.ID
	rev8.UpdatedAt = mergeTime

	thread2 := model.Thread{
		ID:     "01THREADPRLEVEL00000000002",
		Kind:   model.ThreadPRLevel,
		Status: model.ThreadOpen,
		Comments: []model.ThreadComment{
			{
				Body:          "Published in advisory.",
				Timestamp:     postClosureTime,
				SourceHeadSHA: sourceHead2,
				BaseHeadSHA:   baseHead,
				PostClosure:   true,
			},
		},
	}
	rev9 := rev8
	rev9.Threads = []model.Thread{thread1Resolved, thread2}
	rev9.UpdatedAt = postClosureTime

	history := []store.RecordRevision{
		{Timestamp: created, PR: rev1},
		{Timestamp: comment1Time, PR: rev2},
		{Timestamp: rejectTime, PR: rev3},
		{Timestamp: editTime, PR: rev4},
		{Timestamp: replyTime, PR: rev5},
		{Timestamp: resolveTime, PR: rev6},
		{Timestamp: acceptTime, PR: rev7},
		{Timestamp: mergeTime, PR: rev8},
		{Timestamp: postClosureTime, PR: rev9},
	}

	got := FormatRecordMarkdown(rev9, history)

	for _, forbidden := range []string{secretWT, secretRoot, "source_worktree_path", "repository_root"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("export leaked local path field %q:\n%s", forbidden, got)
		}
	}

	for _, want := range []string{
		"# Fix advisory boundary check (v2)",
		"- **ID:** `01JEXPORTTEST0000000000001`",
		"- **State:** `merged`",
		"- **Source branch:** `fix/advisory`",
		"- **Base branch:** `main`",
		"- **Merged:** `2026-12-01T10:35:00Z` (event `01EVENTACCEPT0000000000002`)",
		"Enforce non-empty issuer.\n\nIncludes regression test.",
		"### 1. `rejected` — `2026-12-01T10:10:00Z`",
		"- **Event ID:** `01EVENTREJECT0000000000001`",
		"- **Source head:** `" + sourceHead1 + "`",
		"- **Base head:** `" + baseHead + "`",
		"- **Merge base:** `" + mergeBase + "`",
		"### 2. `accepted` — `2026-12-01T10:30:00Z`",
		"- **Predecessor:** `01EVENTREJECT0000000000001`",
		"2 thread(s): 1 open, 1 resolved, 0 outdated.",
		"### Thread `01THREADANCHORED0000000001` (`anchored`, `resolved`)",
		"- **Anchor:** `internal/auth/check.go` (`source` (new), lines 42-45)",
		"- **Resolution:** `resolved` (resolved at `2026-12-01T10:25:00Z`)",
		"Reject empty issuer here.",
		"Added check and unit test.",
		"### Thread `01THREADPRLEVEL00000000002` (`pr-level`, `open`)",
		"#### Comment 1 — `2026-12-01T10:40:00Z` (post-closure)",
		"Published in advisory.",
		"## Record History",
		"Created PR (`fix/advisory` -> `main`)",
		"Updated title",
		"Updated description",
		"Resolved thread `01THREADANCHORED0000000001`",
		"Merged PR into `main` (event `01EVENTACCEPT0000000000002`)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("export missing %q:\n%s", want, got)
		}
	}
}

func TestFormatRecordMarkdownHandlesTagBaseClosureAndEmptySections(t *testing.T) {
	created := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	closed := created.Add(1 * time.Hour)
	const (
		tagObj    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		tagCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		landed    = "cccccccccccccccccccccccccccccccccccccccc"
	)

	pr := model.PR2{
		Schema:             2,
		ID:                 "01JEXPORTTAGBASE0000000002",
		Title:              "Release review\nwith newline",
		SourceBranch:       "release/1.2",
		SourceWorktreePath: "/tmp/should-never-appear",
		BaseBranch:         "refs/tags/1.2.0",
		BaseTag: &model.TagBase{
			Ref:       "refs/tags/1.2.0",
			ObjectSHA: tagObj,
			CommitSHA: tagCommit,
		},
		RepositoryRoot: "/tmp/also-never-appear",
		State:          model.PRStateClosed,
		Closure: &model.Closure{
			Reason:              model.ClosureIntegrated,
			DestinationBranch:   "main",
			ResultingCommitSHAs: []string{landed},
			Note:                "Integrated after tag audit",
		},
		CreatedAt: created,
		UpdatedAt: closed,
		ClosedAt:  &closed,
	}

	got := FormatRecordMarkdown(pr, nil)

	for _, forbidden := range []string{"/tmp/should-never-appear", "/tmp/also-never-appear"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("export leaked local path %q:\n%s", forbidden, got)
		}
	}
	for _, want := range []string{
		"# Release review with newline\n",
		"- **State:** `closed (integrated)`",
		"- **Base tag:** `refs/tags/1.2.0` (object `" + tagObj + "`, commit `" + tagCommit + "`)",
		"_No description._",
		"## Closure",
		"- **Reason:** `integrated`",
		"- **Destination:** `main`",
		"- **Resulting commits:** `" + landed + "`",
		"- **Note:** Integrated after tag audit",
		"_No review events._",
		"_No threads._",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("export missing %q:\n%s", want, got)
		}
	}
}

func TestExportMarkdownFromRemoteFetchedRefsWithoutSourceWorktree(t *testing.T) {
	ctx := context.Background()
	origin := t.TempDir()
	runExportGit(t, origin, "init", "--bare")

	srcRepo, svc := newBranchService(t)
	runExportGit(t, srcRepo, "remote", "add", "origin", origin)
	runExportGit(t, srcRepo, "push", "origin", "main")

	pr, _, err := svc.CreatePR(ctx, CreatePRRequest{
		Title:       "Remote fetched review",
		Description: "Verify export without local source worktree.",
		Worktree:    srcRepo,
	})
	if err != nil {
		t.Fatal(err)
	}

	report, err := svc.ReviewPR(ctx, pr.ID)
	if err != nil {
		t.Fatal(err)
	}
	commented, _, err := svc.CommentPR2(ctx, pr.ID, ThreadCommentRequest{
		File:      "sample.txt",
		LineStart: 2,
		Side:      model.DiffSideSource,
		Text:      "Check line 2.",
	})
	if err != nil {
		t.Fatal(err)
	}
	threadID := commented.Threads[0].ID
	if _, _, err := svc.SetThreadStatus(pr.ID, threadID, model.ThreadResolved); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ApprovePR(ctx, pr.ID, ExpectedHeads{Source: report.Basis.SourceHeadSHA, Base: report.Basis.BaseHeadSHA}); err != nil {
		t.Fatal(err)
	}

	// Push only refs/gitpr/pr/<id>/* (no feature branch, no index refs).
	runExportGit(t, srcRepo, "push", "origin", "refs/gitpr/pr/"+pr.ID+"/*:refs/gitpr/pr/"+pr.ID+"/*")

	// Clone into a fresh repository with no worktree or branch for the PR source.
	cloneDir := filepath.Join(t.TempDir(), "clone")
	runExportGit(t, filepath.Dir(cloneDir), "clone", origin, cloneDir)
	runExportGit(t, cloneDir, "fetch", "origin", "refs/gitpr/pr/"+pr.ID+"/*:refs/gitpr/pr/"+pr.ID+"/*")

	readSvc, err := NewReadOnlyService(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	md, err := readSvc.ExportMarkdown(pr.ID)
	if err != nil {
		t.Fatalf("ExportMarkdown in remote clone failed: %v", err)
	}
	for _, forbidden := range []string{srcRepo, pr.SourceWorktreePath, pr.RepositoryRoot} {
		if forbidden != "" && strings.Contains(md, forbidden) {
			t.Errorf("export leaked local path %q:\n%s", forbidden, md)
		}
	}
	for _, want := range []string{
		"# Remote fetched review",
		"Verify export without local source worktree.",
		"- **Source branch:** `feature`",
		"- **Base branch:** `main`",
		report.Basis.SourceHeadSHA,
		report.Basis.BaseHeadSHA,
		"`accepted`",
		"Check line 2.",
		"Resolved thread `" + threadID + "`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("remote clone export missing %q:\n%s", want, md)
		}
	}

	// Also verify export works directly inside a bare repository.
	bareSvc, err := NewReadOnlyService(origin)
	if err != nil {
		t.Fatal(err)
	}
	bareMD, err := bareSvc.ExportMarkdown(pr.ID)
	if err != nil {
		t.Fatalf("ExportMarkdown in bare repo failed: %v", err)
	}
	if bareMD != md {
		t.Fatalf("bare repo export differed from clone export:\n--- bare ---\n%s\n--- clone ---\n%s", bareMD, md)
	}
}

func runExportGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %s: %v", strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return strings.TrimSpace(string(out))
}
