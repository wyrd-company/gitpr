package app

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/wyrd-company/gitpr/internal/model"
	"github.com/wyrd-company/gitpr/internal/store"
)

// NewReadOnlyService opens a service backed by a worktree or bare Git directory
// for commands that inspect only refs/gitpr/ metadata.
func NewReadOnlyService(root string) (*Service, error) {
	st, err := store.NewAllowBare(root)
	if err != nil {
		return nil, err
	}
	return &Service{store: st}, nil
}

// ExportMarkdown renders a PR review record and its metadata history as
// human-readable Markdown without local machine paths.
func (s *Service) ExportMarkdown(id string) (string, error) {
	pr, metaVersion, err := s.store.LoadPR(id)
	if err != nil {
		return "", err
	}
	history, err := s.store.LoadPRHistoryAt(metaVersion)
	if err != nil {
		return "", err
	}
	return FormatRecordMarkdown(pr, history), nil
}

type historyEntry struct {
	Timestamp time.Time
	Summary   string
}

type threadStatusTransition struct {
	Status    model.ThreadStatus
	Timestamp time.Time
}

// FormatRecordMarkdown formats a schema-2 PR record and its chronological
// metadata revisions as self-contained Markdown. Local machine paths
// (source_worktree_path, repository_root) are intentionally omitted.
func FormatRecordMarkdown(pr model.PR2, history []store.RecordRevision) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# %s\n\n", sanitizeHeadingText(pr.Title))

	stateValue := string(pr.State)
	if pr.State == model.PRStateClosed && pr.Closure != nil && pr.Closure.Reason != "" {
		stateValue = fmt.Sprintf("%s (%s)", pr.State, pr.Closure.Reason)
	}
	fmt.Fprintf(&b, "- **ID:** `%s`\n", pr.ID)
	fmt.Fprintf(&b, "- **State:** `%s`\n", stateValue)
	fmt.Fprintf(&b, "- **Source branch:** `%s`\n", pr.SourceBranch)
	if pr.BaseTag != nil {
		fmt.Fprintf(&b, "- **Base tag:** `%s` (object `%s`, commit `%s`)\n", pr.BaseTag.Ref, pr.BaseTag.ObjectSHA, pr.BaseTag.CommitSHA)
	} else {
		fmt.Fprintf(&b, "- **Base branch:** `%s`\n", pr.BaseBranch)
	}
	if !pr.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "- **Created:** `%s`\n", formatTimestamp(pr.CreatedAt))
	}
	if !pr.UpdatedAt.IsZero() {
		fmt.Fprintf(&b, "- **Updated:** `%s`\n", formatTimestamp(pr.UpdatedAt))
	}
	if pr.MergedAt != nil && !pr.MergedAt.IsZero() {
		if pr.MergedEventID != "" {
			fmt.Fprintf(&b, "- **Merged:** `%s` (event `%s`)\n", formatTimestamp(*pr.MergedAt), pr.MergedEventID)
		} else {
			fmt.Fprintf(&b, "- **Merged:** `%s`\n", formatTimestamp(*pr.MergedAt))
		}
	}
	if pr.ClosedAt != nil && !pr.ClosedAt.IsZero() {
		fmt.Fprintf(&b, "- **Closed:** `%s`\n", formatTimestamp(*pr.ClosedAt))
	}

	b.WriteString("\n## Description\n\n")
	if strings.TrimSpace(pr.Description) == "" {
		b.WriteString("_No description._\n")
	} else {
		b.WriteString(normalizeMarkdownBody(pr.Description))
		b.WriteByte('\n')
	}

	if pr.Closure != nil {
		b.WriteString("\n## Closure\n\n")
		fmt.Fprintf(&b, "- **Reason:** `%s`\n", pr.Closure.Reason)
		if pr.Closure.DestinationBranch != "" {
			fmt.Fprintf(&b, "- **Destination:** `%s`\n", pr.Closure.DestinationBranch)
		}
		if len(pr.Closure.ResultingCommitSHAs) > 0 {
			fmt.Fprintf(&b, "- **Resulting commits:** %s\n", formatInlineCodeList(pr.Closure.ResultingCommitSHAs))
		}
		if len(pr.Closure.PatchEquivalentIdentities) > 0 {
			fmt.Fprintf(&b, "- **Patch identities:** %s\n", formatInlineCodeList(pr.Closure.PatchEquivalentIdentities))
		}
		if pr.Closure.ReplacingPRID != "" {
			fmt.Fprintf(&b, "- **Superseded by:** `%s`\n", pr.Closure.ReplacingPRID)
		}
		if pr.Closure.Note != "" {
			fmt.Fprintf(&b, "- **Note:** %s\n", sanitizeHeadingText(pr.Closure.Note))
		}
	}

	b.WriteString("\n## Review Events\n\n")
	if len(pr.Events) == 0 {
		b.WriteString("_No review events._\n")
	} else {
		for i, event := range pr.Events {
			if i > 0 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "### %d. `%s` — `%s`\n\n", i+1, event.Verdict, formatTimestamp(event.Timestamp))
			fmt.Fprintf(&b, "- **Event ID:** `%s`\n", event.ID)
			fmt.Fprintf(&b, "- **Source head:** `%s`\n", event.SourceHeadSHA)
			fmt.Fprintf(&b, "- **Base head:** `%s`\n", event.BaseHeadSHA)
			fmt.Fprintf(&b, "- **Merge base:** `%s`\n", event.MergeBaseSHA)
			if event.PredecessorEventID != "" {
				fmt.Fprintf(&b, "- **Predecessor:** `%s`\n", event.PredecessorEventID)
			}
		}
	}

	transitions, entries := extractHistory(pr, history)

	b.WriteString("\n## Threads\n\n")
	if len(pr.Threads) == 0 {
		b.WriteString("_No threads._\n")
	} else {
		openCount, resolvedCount, outdatedCount := 0, 0, 0
		for _, thread := range pr.Threads {
			if thread.Status == model.ThreadResolved {
				resolvedCount++
			} else {
				openCount++
			}
			if thread.Outdated {
				outdatedCount++
			}
		}
		fmt.Fprintf(&b, "%d thread(s): %d open, %d resolved, %d outdated.\n", len(pr.Threads), openCount, resolvedCount, outdatedCount)

		for _, thread := range pr.Threads {
			qualifiers := fmt.Sprintf("`%s`, `%s`", thread.Kind, thread.Status)
			if thread.Outdated {
				qualifiers += ", outdated"
			}
			fmt.Fprintf(&b, "\n### Thread `%s` (%s)\n\n", thread.ID, qualifiers)
			if thread.Kind == model.ThreadAnchored && thread.Anchor != nil {
				anchorFile := sanitizeAnchorFile(thread.Anchor.File, pr.SourceWorktreePath, pr.RepositoryRoot)
				fmt.Fprintf(&b, "- **Anchor:** `%s` (%s, %s)\n", anchorFile, formatDiffSide(thread.Anchor.Side), formatLineRange(thread.Anchor.LineStart, thread.Anchor.LineEnd))
				fmt.Fprintf(&b, "- **Anchor heads:** source `%s`, base `%s`\n", thread.Anchor.SourceHeadSHA, thread.Anchor.BaseHeadSHA)
			}
			if tr, ok := transitions[thread.ID]; ok && tr.Status == thread.Status && !tr.Timestamp.IsZero() {
				action := "reopened"
				if tr.Status == model.ThreadResolved {
					action = "resolved"
				}
				fmt.Fprintf(&b, "- **Resolution:** `%s` (%s at `%s`)\n", thread.Status, action, formatTimestamp(tr.Timestamp))
			} else {
				fmt.Fprintf(&b, "- **Resolution:** `%s`\n", thread.Status)
			}
			for j, comment := range thread.Comments {
				marker := ""
				if comment.PostClosure {
					marker = " (post-closure)"
				}
				fmt.Fprintf(&b, "\n#### Comment %d — `%s`%s\n\n", j+1, formatTimestamp(comment.Timestamp), marker)
				fmt.Fprintf(&b, "- **Heads:** source `%s`, base `%s`\n\n", comment.SourceHeadSHA, comment.BaseHeadSHA)
				b.WriteString(normalizeMarkdownBody(comment.Body))
				b.WriteByte('\n')
			}
		}
	}

	if len(entries) > 0 {
		b.WriteString("\n## Record History\n\n")
		for _, entry := range entries {
			if !entry.Timestamp.IsZero() {
				fmt.Fprintf(&b, "- `%s` — %s\n", formatTimestamp(entry.Timestamp), entry.Summary)
			} else {
				fmt.Fprintf(&b, "- %s\n", entry.Summary)
			}
		}
	}

	return b.String()
}

func extractHistory(tip model.PR2, revisions []store.RecordRevision) (map[string]threadStatusTransition, []historyEntry) {
	transitions := make(map[string]threadStatusTransition)
	if len(revisions) == 0 {
		revisions = []store.RecordRevision{{Timestamp: tip.UpdatedAt, PR: tip}}
	}

	var entries []historyEntry
	first := revisions[0]
	createdAt := first.PR.CreatedAt
	if createdAt.IsZero() {
		createdAt = first.Timestamp
	}
	baseLabel := first.PR.BaseBranch
	if first.PR.BaseTag != nil {
		baseLabel = first.PR.BaseTag.Ref
	}
	entries = append(entries, historyEntry{
		Timestamp: createdAt,
		Summary:   fmt.Sprintf("Created PR (`%s` -> `%s`)", first.PR.SourceBranch, baseLabel),
	})

	for i := 1; i < len(revisions); i++ {
		prev := revisions[i-1].PR
		curr := revisions[i].PR
		ts := curr.UpdatedAt
		if ts.IsZero() {
			ts = revisions[i].Timestamp
		}

		if curr.Title != prev.Title {
			entries = append(entries, historyEntry{Timestamp: ts, Summary: "Updated title"})
		}
		if curr.Description != prev.Description {
			entries = append(entries, historyEntry{Timestamp: ts, Summary: "Updated description"})
		}

		for j := len(prev.Events); j < len(curr.Events); j++ {
			ev := curr.Events[j]
			evTime := ev.Timestamp
			if evTime.IsZero() {
				evTime = ts
			}
			entries = append(entries, historyEntry{
				Timestamp: evTime,
				Summary:   fmt.Sprintf("Recorded `%s` review event `%s` (source `%s`, base `%s`)", ev.Verdict, ev.ID, shortSHA(ev.SourceHeadSHA), shortSHA(ev.BaseHeadSHA)),
			})
		}

		prevThreads := make(map[string]model.Thread, len(prev.Threads))
		for _, th := range prev.Threads {
			prevThreads[th.ID] = th
		}
		for _, th := range curr.Threads {
			old, existed := prevThreads[th.ID]
			if !existed {
				commentTime := ts
				postClosure := ""
				if len(th.Comments) > 0 {
					if !th.Comments[0].Timestamp.IsZero() {
						commentTime = th.Comments[0].Timestamp
					}
					if th.Comments[0].PostClosure {
						postClosure = " (post-closure)"
					}
				}
				loc := ""
				if th.Kind == model.ThreadAnchored && th.Anchor != nil {
					anchorFile := sanitizeAnchorFile(th.Anchor.File, curr.SourceWorktreePath, curr.RepositoryRoot)
					loc = fmt.Sprintf(" on `%s` (%s)", anchorFile, formatLineRange(th.Anchor.LineStart, th.Anchor.LineEnd))
				}
				entries = append(entries, historyEntry{
					Timestamp: commentTime,
					Summary:   fmt.Sprintf("Opened `%s` thread `%s`%s%s", th.Kind, th.ID, loc, postClosure),
				})
				continue
			}
			for j := len(old.Comments); j < len(th.Comments); j++ {
				c := th.Comments[j]
				commentTime := c.Timestamp
				if commentTime.IsZero() {
					commentTime = ts
				}
				postClosure := ""
				if c.PostClosure {
					postClosure = " (post-closure)"
				}
				entries = append(entries, historyEntry{
					Timestamp: commentTime,
					Summary:   fmt.Sprintf("Replied in thread `%s`%s", th.ID, postClosure),
				})
			}
			if th.Status != old.Status {
				transitions[th.ID] = threadStatusTransition{Status: th.Status, Timestamp: ts}
				verb := "Reopened"
				if th.Status == model.ThreadResolved {
					verb = "Resolved"
				}
				entries = append(entries, historyEntry{
					Timestamp: ts,
					Summary:   fmt.Sprintf("%s thread `%s`", verb, th.ID),
				})
			}
			if th.Outdated != old.Outdated {
				summary := fmt.Sprintf("Remapped thread `%s` (no longer outdated)", th.ID)
				if th.Outdated {
					summary = fmt.Sprintf("Marked thread `%s` outdated", th.ID)
				}
				entries = append(entries, historyEntry{
					Timestamp: ts,
					Summary:   summary,
				})
			}
		}

		if curr.State != prev.State {
			switch curr.State {
			case model.PRStateMerged:
				mergedAt := ts
				if curr.MergedAt != nil && !curr.MergedAt.IsZero() {
					mergedAt = *curr.MergedAt
				}
				if curr.MergedEventID != "" {
					entries = append(entries, historyEntry{
						Timestamp: mergedAt,
						Summary:   fmt.Sprintf("Merged PR into `%s` (event `%s`)", curr.BaseBranch, curr.MergedEventID),
					})
				} else {
					entries = append(entries, historyEntry{
						Timestamp: mergedAt,
						Summary:   fmt.Sprintf("Merged PR into `%s`", curr.BaseBranch),
					})
				}
			case model.PRStateClosed:
				closedAt := ts
				if curr.ClosedAt != nil && !curr.ClosedAt.IsZero() {
					closedAt = *curr.ClosedAt
				}
				reason := "closed"
				if curr.Closure != nil && curr.Closure.Reason != "" {
					reason = string(curr.Closure.Reason)
				}
				entries = append(entries, historyEntry{
					Timestamp: closedAt,
					Summary:   fmt.Sprintf("Closed PR as `%s`", reason),
				})
			}
		}
	}

	return transitions, entries
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatDiffSide(side model.DiffSide) string {
	switch side {
	case model.DiffSideSource:
		return "`source` (new)"
	case model.DiffSideBase:
		return "`base` (old)"
	default:
		return fmt.Sprintf("`%s`", side)
	}
}

func formatLineRange(start, end int) string {
	if end <= 0 || end == start {
		return fmt.Sprintf("line %d", start)
	}
	return fmt.Sprintf("lines %d-%d", start, end)
}

func formatInlineCodeList(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = fmt.Sprintf("`%s`", v)
	}
	return strings.Join(parts, ", ")
}

func sanitizeHeadingText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func normalizeMarkdownBody(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	return closeUnclosedFence(s)
}

// closeUnclosedFence closes any unclosed CommonMark fenced code block so
// user-authored descriptions or comments cannot absorb subsequent sections.
// Container prefixes (blockquotes and list markers) are stripped before
// matching opening/closing fences so valid fenced blocks inside lists stay intact.
func closeUnclosedFence(body string) string {
	var openChar byte
	openLen := 0
	for _, line := range strings.Split(body, "\n") {
		content := stripBlockContainerPrefixes(line)
		trimmed := strings.TrimLeft(content, " \t")
		if len(trimmed) < 3 {
			continue
		}
		// Outside an open fence, ignore deeply indented top-level lines (4+ spaces)
		// that had no container prefix, since CommonMark parses them as indented code.
		if openLen == 0 && content == line && countLeadingSpaces(line) > 3 {
			continue
		}
		ch := trimmed[0]
		if ch != '`' && ch != '~' {
			continue
		}
		count := 0
		for count < len(trimmed) && trimmed[count] == ch {
			count++
		}
		if count < 3 {
			continue
		}
		rest := strings.TrimSpace(trimmed[count:])
		if openLen == 0 {
			if ch == '`' && strings.ContainsRune(rest, '`') {
				continue
			}
			openChar = ch
			openLen = count
		} else if ch == openChar && count >= openLen && rest == "" {
			openChar = 0
			openLen = 0
		}
	}
	if openLen > 0 {
		return body + "\n" + strings.Repeat(string(openChar), openLen)
	}
	return body
}

func countLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

// stripBlockContainerPrefixes strips leading blockquote (`>`) and list item
// (`- `, `* `, `+ `, `1. `, `1) `) markers so fenced code blocks nested in
// lists or quotes are matched symmetrically for both opening and closing lines.
func stripBlockContainerPrefixes(line string) string {
	s := line
	for {
		trimmed := strings.TrimLeft(s, " ")
		if strings.HasPrefix(trimmed, ">") {
			s = strings.TrimPrefix(trimmed[1:], " ")
			continue
		}
		if len(trimmed) >= 2 && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && (trimmed[1] == ' ' || trimmed[1] == '\t') {
			s = trimmed[2:]
			continue
		}
		// Ordered list marker: 1-9 digits followed by '.' or ')' and space/tab.
		digits := 0
		for digits < len(trimmed) && digits < 9 && trimmed[digits] >= '0' && trimmed[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits+1 < len(trimmed) && (trimmed[digits] == '.' || trimmed[digits] == ')') && (trimmed[digits+1] == ' ' || trimmed[digits+1] == '\t') {
			s = trimmed[digits+2:]
			continue
		}
		break
	}
	return s
}

// sanitizeAnchorFile converts absolute anchor paths under recorded roots to
// repository-relative paths and redacts any other absolute local path
// (including Unix, Windows drive, and UNC paths on any host OS).
func sanitizeAnchorFile(file, worktreePath, repoRoot string) string {
	file = strings.TrimSpace(file)
	if !isAbsoluteLocalPath(file) {
		return file
	}
	normFile := normalizeSlashPath(file)
	for _, root := range []string{worktreePath, repoRoot} {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		normRoot := strings.TrimRight(normalizeSlashPath(root), "/")
		if normRoot != "" && strings.HasPrefix(normFile, normRoot+"/") {
			rel := strings.TrimPrefix(normFile, normRoot+"/")
			if rel != "" && rel != "." && rel != ".." && !strings.HasPrefix(rel, "../") {
				return rel
			}
		}
	}
	base := path.Base(normFile)
	if base == "" || base == "." || base == "/" {
		return "<redacted-path>"
	}
	return "<redacted-path>/" + base
}

func normalizeSlashPath(p string) string {
	s := strings.ReplaceAll(p, `\`, "/")
	// Keep Windows drive prefix (e.g. "C:") intact while cleaning the rest.
	if len(s) >= 2 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' {
		drive := strings.ToUpper(s[:2])
		rest := path.Clean("/" + strings.TrimPrefix(s[2:], "/"))
		return drive + rest
	}
	return path.Clean(s)
}

func isAbsoluteLocalPath(p string) bool {
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	// Windows drive-letter paths such as C:\foo or C:/foo.
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return false
}

func shortSHA(sha string) string {
	if len(sha) <= 12 {
		return sha
	}
	return sha[:12]
}
