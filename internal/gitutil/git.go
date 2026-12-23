package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	diffpkg "github.com/sourcegraph/go-diff/diff"

	"github.com/wyrd-company/gitpr/internal/model"
)

type Repo struct {
	WorktreePath string
	RepoRoot     string
	CommonRoot   string
}

func Open(path string) (*Repo, error) {
	if path == "" {
		path = "."
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	root, err := runGit(context.Background(), absPath, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("determine repo root: %w", err)
	}

	commonDir, err := runGit(context.Background(), absPath, "rev-parse", "--git-common-dir")
	if err != nil {
		return nil, fmt.Errorf("determine git common dir: %w", err)
	}
	commonDir = strings.TrimSpace(commonDir)
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(strings.TrimSpace(root), commonDir)
	}

	commonRoot := commonDir
	if filepath.Base(commonDir) == ".git" {
		commonRoot = filepath.Dir(commonDir)
	}

	return &Repo{
		WorktreePath: absPath,
		RepoRoot:     strings.TrimSpace(root),
		CommonRoot:   filepath.Clean(commonRoot),
	}, nil
}

// OpenAllowBare opens a Git repository from either a worktree or a bare Git directory.
// Read-only commands that inspect only refs/gitpr/ metadata can work without a worktree.
func OpenAllowBare(path string) (*Repo, error) {
	if repo, err := Open(path); err == nil {
		return repo, nil
	}
	if path == "" {
		path = "."
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	isBare, err := runGit(context.Background(), absPath, "rev-parse", "--is-bare-repository")
	if err != nil {
		return nil, fmt.Errorf("determine repo root: %w", err)
	}
	if strings.TrimSpace(isBare) != "true" {
		return Open(path)
	}
	commonDir, err := runGit(context.Background(), absPath, "rev-parse", "--git-common-dir")
	if err != nil {
		return nil, fmt.Errorf("determine git common dir: %w", err)
	}
	commonDir = strings.TrimSpace(commonDir)
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(absPath, commonDir)
	}
	return &Repo{
		CommonRoot: filepath.Clean(commonDir),
	}, nil
}

func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	out, err := runGit(ctx, r.WorktreePath, "branch", "--show-current")
	if err != nil {
		return "", err
	}

	branch := strings.TrimSpace(out)
	if branch == "" {
		return "", errors.New("current worktree is not on a branch")
	}
	return branch, nil
}

func (r *Repo) HeadSHA(ctx context.Context, ref string) (string, error) {
	out, err := runGit(ctx, r.WorktreePath, "rev-parse", ref)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (r *Repo) CommitExists(ctx context.Context, oid string) bool {
	_, err := runGit(ctx, r.WorktreePath, "cat-file", "-e", oid+"^{commit}")
	return err == nil
}

func (r *Repo) MergeBase(ctx context.Context, leftRef, rightRef string) (string, error) {
	out, err := runGit(ctx, r.WorktreePath, "merge-base", leftRef, rightRef)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (r *Repo) IsAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	_, err := runGit(ctx, r.WorktreePath, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func (r *Repo) FileContentAtRef(ctx context.Context, ref, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", os.ErrNotExist
	}

	out, err := runGit(ctx, r.CommonRoot, "show", ref+":"+path)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "does not exist") || strings.Contains(msg, "invalid object name") || strings.Contains(msg, "exists on disk, but not in") {
			return "", os.ErrNotExist
		}
		return "", err
	}
	return out, nil
}

func (r *Repo) DetectDefaultBranch(ctx context.Context, configured string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		return strings.TrimSpace(configured), nil
	}

	candidates := []func() (string, error){
		func() (string, error) {
			out, err := runGit(ctx, r.WorktreePath, "symbolic-ref", "refs/remotes/origin/HEAD")
			if err != nil {
				return "", err
			}
			ref := strings.TrimSpace(out)
			return strings.TrimPrefix(ref, "refs/remotes/origin/"), nil
		},
		func() (string, error) {
			if ok, _ := r.BranchExists(ctx, "main"); ok {
				return "main", nil
			}
			return "", errors.New("main not found")
		},
		func() (string, error) {
			if ok, _ := r.BranchExists(ctx, "master"); ok {
				return "master", nil
			}
			return "", errors.New("master not found")
		},
	}

	for _, candidate := range candidates {
		branch, err := candidate()
		if err == nil && branch != "" {
			return branch, nil
		}
	}

	return "", errors.New("unable to detect default branch; pass --base to create")
}

func (r *Repo) BranchExists(ctx context.Context, branch string) (bool, error) {
	_, err := runGit(ctx, r.WorktreePath, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}

	return false, err
}

func (r *Repo) FileDiffs(ctx context.Context, baseBranch, sourceBranch string) ([]model.FileDiff, error) {
	output, err := runGit(ctx, r.WorktreePath, "-c", "core.quotePath=true", "diff", "--raw", "-z", "--patch",
		"--find-renames", "--unified=3", "--src-prefix=a/", "--dst-prefix=b/", "--no-color", "--no-ext-diff",
		"--submodule=short", baseBranch+"..."+sourceBranch, "--")
	if err != nil {
		return nil, err
	}
	if output == "" {
		return nil, nil
	}

	// Git writes exact paths in its NUL-delimited raw records, followed by
	// patches in the same order. A patch header can quote those same paths.
	raw, patch, ok := strings.Cut(output, "\x00\x00")
	const header = "diff --git "
	if !ok || !strings.HasPrefix(patch, header) {
		return nil, errors.New("missing patch headers in git diff output")
	}
	patches := strings.Split(strings.TrimPrefix(patch, header), "\n"+header)
	files := make([]model.FileDiff, 0, len(patches))
	fields := strings.Split(raw, "\x00")
	for i := 0; i < len(fields); i += 2 {
		status := fields[i][strings.LastIndexByte(fields[i], ' ')+1:]
		if status == "" || i+1 >= len(fields) {
			return nil, errors.New("invalid raw git diff record")
		}
		path := fields[i+1]
		switch status[0] {
		case 'A':
			files = append(files, model.FileDiff{NewPath: path, Status: "added"})
		case 'D':
			files = append(files, model.FileDiff{OldPath: path, Status: "deleted"})
		case 'C', 'R':
			i++
			if i+1 >= len(fields) {
				return nil, errors.New("missing destination path in raw git diff record")
			}
			files = append(files, model.FileDiff{OldPath: path, NewPath: fields[i+1], Status: "renamed"})
		case 'T':
			// A type change is one raw record and two patches.
			files = append(files, model.FileDiff{OldPath: path, Status: "deleted"}, model.FileDiff{NewPath: path, Status: "added"})
		default:
			files = append(files, model.FileDiff{OldPath: path, NewPath: path, Status: "modified"})
		}
	}
	if len(files) != len(patches) {
		return nil, errors.New("raw git diff records do not match patch count")
	}
	for i, filePatch := range patches {
		// Blob IDs can change after rebasing over edits outside the patch's hunks.
		if index := strings.Index(filePatch, "\nindex "); index >= 0 {
			_, rest, _ := strings.Cut(filePatch[index+1:], "\n")
			filePatch = filePatch[:index] + "\n" + rest
		}
		files[i].Patch = header + strings.TrimSuffix(filePatch, "\n")
		files[i].Hunks, err = parsePatchHunks(filePatch)
		if err != nil {
			return nil, fmt.Errorf("parse diff hunks: %w", err)
		}
	}
	return files, nil
}

func (r *Repo) worktreesForBranch(ctx context.Context, branch string) ([]string, error) {
	out, err := runGit(ctx, r.WorktreePath, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}

	targetRef := "refs/heads/" + branch
	var worktrees []string
	for _, record := range strings.Split(out, "\x00\x00") {
		var path string
		var branchRef string
		for _, field := range strings.Split(record, "\x00") {
			switch {
			case strings.HasPrefix(field, "worktree "):
				path = strings.TrimPrefix(field, "worktree ")
			case strings.HasPrefix(field, "branch "):
				branchRef = strings.TrimPrefix(field, "branch ")
			}
		}
		if path != "" && branchRef == targetRef {
			worktrees = append(worktrees, path)
		}
	}

	return worktrees, nil
}

func (r *Repo) PrepareBranchRefUpdate(ctx context.Context, branch string) (string, error) {
	worktrees, err := r.worktreesForBranch(ctx, branch)
	if err != nil {
		return "", fmt.Errorf("find worktrees for %s: %w", branch, err)
	}
	if len(worktrees) > 1 {
		return "", fmt.Errorf("base branch %s is checked out in multiple worktrees; detach it in all but one before merging", branch)
	}
	if len(worktrees) == 0 {
		return "", nil
	}
	status, err := runGit(ctx, worktrees[0], "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("inspect base worktree %s: %w", worktrees[0], err)
	}
	if strings.TrimSpace(status) != "" {
		return "", fmt.Errorf("base branch %s worktree %s is dirty; commit or discard its changes before merging", branch, worktrees[0])
	}
	return worktrees[0], nil
}

func (r *Repo) RefreshWorktree(ctx context.Context, path, head string) error {
	if _, err := runGit(ctx, path, "read-tree", "--reset", "-u", head); err != nil {
		return fmt.Errorf("refresh worktree %s: %w", path, err)
	}
	return nil
}

func (r *Repo) WorktreeDirtyAgainst(ctx context.Context, path, expectedHead string) (bool, error) {
	if _, err := runGit(ctx, path, "diff", "--quiet", expectedHead, "--"); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return true, nil
		}
		return false, err
	}
	untracked, err := runGit(ctx, path, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(untracked) != "", nil
}

func (r *Repo) CleanupSourceWorktree(ctx context.Context, sourceWorktreePath, sourceBranch string) error {
	currentWD, err := os.Getwd()
	if err == nil {
		currentWD, _ = filepath.Abs(currentWD)
		sourceWorktreePath, _ = filepath.Abs(sourceWorktreePath)
		if currentWD == sourceWorktreePath || strings.HasPrefix(currentWD, sourceWorktreePath+string(filepath.Separator)) {
			return fmt.Errorf("cannot remove current working directory worktree %s", sourceWorktreePath)
		}
	}

	if _, err := runGit(ctx, r.WorktreePath, "worktree", "remove", "--force", sourceWorktreePath); err != nil {
		return err
	}

	if sourceBranch != "" {
		if _, err := runGit(ctx, r.WorktreePath, "branch", "-D", sourceBranch); err != nil {
			return err
		}
	}

	return nil
}

func parsePatchHunks(patch string) ([]model.Hunk, error) {
	const hunkHeader = "\n@@ "
	_, body, ok := strings.Cut(patch, hunkHeader)
	if !ok {
		return []model.Hunk{}, nil
	}
	hunks, err := diffpkg.ParseHunks([]byte("@@ " + body))
	if err != nil {
		return nil, err
	}
	result := make([]model.Hunk, 0, len(hunks))
	for _, hunk := range hunks {
		if hunk == nil {
			continue
		}
		result = append(result, convertHunk(hunk))
	}
	return result, nil
}

func convertHunk(hunk *diffpkg.Hunk) model.Hunk {
	result := model.Hunk{
		Header:   strings.TrimSpace(hunk.Section),
		OldStart: int(hunk.OrigStartLine),
		OldLines: int(hunk.OrigLines),
		NewStart: int(hunk.NewStartLine),
		NewLines: int(hunk.NewLines),
	}

	oldLine := result.OldStart
	newLine := result.NewStart

	lines := strings.Split(strings.TrimRight(string(hunk.Body), "\n"), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}

		prefix := line[0]
		body := line[1:]

		switch prefix {
		case ' ':
			result.Lines = append(result.Lines, model.DiffLine{
				Kind:    "context",
				OldLine: oldLine,
				NewLine: newLine,
				Content: body,
			})
			oldLine++
			newLine++
		case '-':
			result.Lines = append(result.Lines, model.DiffLine{
				Kind:    "delete",
				OldLine: oldLine,
				Content: body,
			})
			oldLine++
		case '+':
			result.Lines = append(result.Lines, model.DiffLine{
				Kind:    "add",
				NewLine: newLine,
				Content: body,
			})
			newLine++
		case '\\':
			continue
		}
	}

	return result
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitWithEnv(ctx, dir, os.Environ(), args...)
}

func runGitWithEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("%s: %w", strings.TrimSpace(stderr.String()), err)
	}

	return stdout.String(), nil
}

func splitNonEmpty(raw string) []string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

// DiffEntries returns raw tree metadata keyed by exact path, without generating
// patches, running text converters, or detecting renames. NUL framing preserves
// whitespace and newlines in paths.
func (r *Repo) DiffEntries(ctx context.Context, fromRef, toRef string) (map[string]string, error) {
	raw, err := runGit(ctx, r.WorktreePath, "diff-tree", "-r", "--raw", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-commit-id", "-z", fromRef, toRef, "--")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(raw, "\x00")
	entries := make(map[string]string)
	for i := 0; i+1 < len(fields); i += 2 {
		entries[fields[i+1]] = fields[i]
	}
	return entries, nil
}

// TagIdentity resolves only a full, valid tag ref and peels that exact object.
func (r *Repo) TagIdentity(ctx context.Context, ref string) (string, string, error) {
	if !strings.HasPrefix(ref, "refs/tags/") {
		return "", "", errors.New("expected a full refs/tags/ identity")
	}
	if _, err := runGit(ctx, r.WorktreePath, "check-ref-format", ref); err != nil {
		return "", "", err
	}
	object, err := runGit(ctx, r.WorktreePath, "rev-parse", "--verify", ref)
	if err != nil {
		return "", "", err
	}
	object = strings.TrimSpace(object)
	commit, err := runGit(ctx, r.WorktreePath, "rev-parse", "--verify", object+"^{commit}")
	if err != nil {
		return "", "", err
	}
	return object, strings.TrimSpace(commit), nil
}
