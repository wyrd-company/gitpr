package gitutil

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFileDiffsPreservesGitPathsAndPatches(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses filenames that Windows cannot create")
	}

	ctx := context.Background()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := runGit(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	const (
		spaces = "b/ leading and trailing \u00a0 "
		quoted = "'quote'\"and\\backslash"
		added  = "added\twith\ncontrols"
		old    = "rename from "
		new    = "rename to\\\t"
		gone   = "deleted "
		link   = "type change "
	)
	git("init", "-b", "main")
	git("config", "user.name", "gitpr tests")
	git("config", "user.email", "gitpr@example.test")
	write(spaces, "before spaces\n")
	write(quoted, "before quotes\n")
	write(old, "content that only moves\n")
	write(gone, "content that disappears\n")
	write(link, "ordinary file\n")
	git("add", "--all")
	git("commit", "-m", "base")
	git("checkout", "-b", "feature")
	write(spaces, "after spaces\n")
	write(quoted, "after quotes\n")
	write(added, "new text\n")
	git("mv", "--", old, new)
	git("rm", "--", gone)
	if err := os.Remove(filepath.Join(dir, link)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(spaces, filepath.Join(dir, link)); err != nil {
		t.Fatal(err)
	}
	git("add", "--all")
	git("commit", "-m", "feature")

	patch := git("-c", "core.quotePath=true", "diff", "--src-prefix=a/", "--dst-prefix=b/", "--find-renames", "--unified=3", "main...feature", "--")
	wantPatch := make([]string, 0)
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if !strings.HasPrefix(line, "index ") {
			wantPatch = append(wantPatch, line)
		}
	}
	git("config", "diff.noprefix", "true")
	git("config", "core.quotePath", "false")
	git("config", "core.abbrev", "12")

	repo := &Repo{WorktreePath: dir}
	files, err := repo.FileDiffs(ctx, "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	wants := []struct {
		oldPath, newPath, status string
		hunks                    int
	}{
		{spaces, spaces, "modified", 1},
		{quoted, quoted, "modified", 1},
		{"", added, "added", 1},
		{old, new, "renamed", 0},
		{gone, "", "deleted", 1},
		{link, "", "deleted", 1},
		{"", link, "added", 1},
	}
	for _, want := range wants {
		var matches int
		for _, file := range files {
			if file.OldPath != want.oldPath || file.NewPath != want.newPath {
				continue
			}
			matches++
			if file.Status != want.status || len(file.Hunks) != want.hunks {
				t.Errorf("file %q -> %q has status %q and %d hunks, want %q and %d hunks", file.OldPath, file.NewPath, file.Status, len(file.Hunks), want.status, want.hunks)
			}
			if file.NewPath == spaces && len(file.Hunks) == 1 {
				lines := file.Hunks[0].Lines
				if len(lines) != 2 || lines[0].Content != "before spaces" || lines[1].Content != "after spaces" {
					t.Errorf("file %q has hunk lines %+v, want the original and replacement lines", spaces, lines)
				}
			}
		}
		if matches != 1 {
			t.Errorf("got %d diffs for %q -> %q, want one", matches, want.oldPath, want.newPath)
		}
	}
	if len(files) != len(wants) {
		t.Errorf("got %d diffs, want %d", len(files), len(wants))
	}
	patches := make([]string, 0, len(files))
	for _, file := range files {
		patches = append(patches, file.Patch)
	}
	if got, want := strings.Join(patches, "\n"), strings.Join(wantPatch, "\n"); got != want {
		t.Errorf("joined patches = %q, want %q", got, want)
	}
	if files, err := repo.FileDiffs(ctx, "main", "main"); len(files) != 0 || err != nil {
		t.Errorf("no-change diff returned %d files and error %v", len(files), err)
	}
}
