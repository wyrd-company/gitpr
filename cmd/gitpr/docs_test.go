package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

type docsManifest struct {
	SchemaVersion int                    `yaml:"schemaVersion"`
	Assets        []string               `yaml:"assets"`
	Products      map[string]docsProduct `yaml:"products"`
}

type docsProduct struct {
	Name        string           `yaml:"name"`
	Version     string           `yaml:"version"`
	DocsVersion string           `yaml:"docs-version"`
	Logo        string           `yaml:"logo"`
	LogoDark    string           `yaml:"logo-dark"`
	Favicon     string           `yaml:"favicon"`
	SocialImage string           `yaml:"social-image"`
	Media       []docsMediaEntry `yaml:"media"`
	Nav         []docsNavSection `yaml:"nav"`
}

type docsMediaEntry struct {
	Src     string `yaml:"src"`
	Caption string `yaml:"caption"`
}

type docsNavSection struct {
	Section string         `yaml:"section"`
	Groups  []docsNavGroup `yaml:"groups"`
}

type docsNavGroup struct {
	Group string   `yaml:"group"`
	Pages []string `yaml:"pages"`
}

type pageFrontMatter struct {
	Product string `yaml:"product"`
	Title   string `yaml:"title"`
}

var rawHTMLPlaceholderRE = regexp.MustCompile(`<[a-zA-Z][a-zA-Z0-9._:-]*>`)

func TestGeneratedCommandReferenceIsCurrent(t *testing.T) {
	refPath := filepath.Join("..", "..", "docs", "user", "reference.md")
	generated := renderCommandReference(newRootCmd())

	if os.Getenv("GITPR_BLESS") == "1" {
		if err := os.WriteFile(refPath, []byte(generated), 0o644); err != nil {
			t.Fatalf("write %s: %v", refPath, err)
		}
		return
	}

	actual, err := os.ReadFile(refPath)
	if err != nil {
		t.Fatalf("read %s: %v", refPath, err)
	}
	if string(actual) != generated {
		t.Fatalf("%s is out of date with Cobra command definitions; run `task docs:generate` to regenerate it", refPath)
	}

	// Independently walk the initialized public Cobra tree (including root flags,
	// `help`, and `completion` + its subcommands) to verify full public coverage.
	root := newRootCmd()
	root.InitDefaultHelpCmd()
	root.InitDefaultHelpFlag()
	root.InitDefaultVersionFlag()
	root.InitDefaultCompletionCmd()

	root.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		want := "`--" + f.Name + "`"
		if !strings.Contains(generated, want) {
			t.Errorf("generated reference missing root flag %s", want)
		}
	})

	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, child := range cmd.Commands() {
			if child.Hidden {
				continue
			}
			want := "### `" + child.CommandPath() + "`"
			if !strings.Contains(generated, want) {
				t.Errorf("generated reference missing public command heading %s", want)
			}
			walk(child)
		}
	}
	walk(root)

	// Verify no unescaped <placeholder> tags appear outside fences and inline code.
	inFence := false
	for idx, line := range strings.Split(generated, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence || strings.HasPrefix(trimmed, "<!--") {
			continue
		}
		segments := strings.Split(line, "`")
		for i := 0; i < len(segments); i += 2 {
			if match := rawHTMLPlaceholderRE.FindString(segments[i]); match != "" {
				t.Errorf("reference.md:%d contains raw HTML-like placeholder %q outside inline code: %s", idx+1, match, line)
			}
		}
	}
}

func TestUserDocsCommandContractMatchesCLI(t *testing.T) {
	dir := newCLITestRepo(t)
	withinDir(t, dir, func() {
		id := strings.Fields(executeCLI(t, "create", "--title", "Contract check"))[2]

		// `list --state all` and `list --all --reason ""` are accepted.
		if out := executeCLI(t, "list", "--state", "all"); !strings.Contains(out, "Contract check") {
			t.Fatalf("list --state all = %q, want PR listed", out)
		}
		if out := executeCLI(t, "list", "--all", "--reason", ""); !strings.Contains(out, "Contract check") {
			t.Fatalf("list --all --reason \"\" = %q, want PR listed", out)
		}

		refusals := []struct {
			name string
			args []string
		}{
			{"list invalid state", []string{"list", "--state", "bogus"}},
			{"list --all with --state", []string{"list", "--all", "--state", "open"}},
			{"list --all with --status", []string{"list", "--all", "--status", "merged"}},
			{"list --all with --reason", []string{"list", "--all", "--reason", "abandoned"}},
			{"list --state with --status", []string{"list", "--state", "open", "--status", "open"}},
			{"list --reason without closed", []string{"list", "--state", "open", "--reason", "abandoned"}},
			{"debug export missing --to", []string{"debug", "export", id}},
			{"approve missing basis", []string{"approve", id}},
			{"reject missing basis", []string{"reject", id}},
			{"edit missing flags", []string{"edit", id}},
			{"close missing --reason", []string{"close", id}},
			{"delete missing --force", []string{"delete", id}},
			{"comment --pr-level with --file", []string{"comment", id, "--pr-level", "--file", "sample.txt", "--text", "note"}},
			{"comment --line-end less than --line-start", []string{"comment", id, "--file", "sample.txt", "--line-start", "8", "--line-end", "6", "--text", "Range"}},
		}

		for _, tc := range refusals {
			cmd := newRootCmd()
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err == nil {
				t.Errorf("%s (%v) unexpectedly succeeded; CLI contract drifted from documented refusals", tc.name, tc.args)
			}
		}
	})

	refText := readTextFile(t, filepath.Join("..", "..", "docs", "user", "reference.md"))
	for _, want := range []string{
		"| `--to` | — | `string` | — | yes | Destination directory |",
		"`" + listStateValues + "`",
		"Requires either `--basis <source-head>:<base-head>` or both `--source-head` and `--base-head`",
	} {
		if !strings.Contains(refText, want) {
			t.Errorf("docs/user/reference.md missing documented constraint %q", want)
		}
	}
}

func TestUserDocsNavigationAndFrontMatter(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	if errs := validateDocsNavigation(docsDir); len(errs) > 0 {
		for _, msg := range errs {
			t.Error(msg)
		}
	}
}

func TestUserDocsLinksAndDesignDocBan(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	if errs := validateDocsLinks(docsDir); len(errs) > 0 {
		for _, msg := range errs {
			t.Error(msg)
		}
	}
}

func TestUserDocsDeclaredAssetsAreUsed(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	if errs := validateDocsAssets(docsDir); len(errs) > 0 {
		for _, msg := range errs {
			t.Error(msg)
		}
	}
}

func TestUserDocsGuardsCatchReferenceLinksAndNestedPages(t *testing.T) {
	srcDir := filepath.Join("..", "..", "docs", "user")
	tmpDocs := filepath.Join(t.TempDir(), "user")
	copyDir(t, srcDir, tmpDocs)

	t.Run("reference-style design link is rejected", func(t *testing.T) {
		usagePath := filepath.Join(tmpDocs, "usage.md")
		orig := readTextFile(t, usagePath)
		defer func() { _ = os.WriteFile(usagePath, []byte(orig), 0o644) }()

		mutated := orig + "\nRead the [design][record].\n\n[record]: https://github.com/wyrd-company/gitpr/blob/main/docs/technical-designs/branch-based-pull-requests.yml\n"
		if err := os.WriteFile(usagePath, []byte(mutated), 0o644); err != nil {
			t.Fatal(err)
		}
		errs := validateDocsLinks(tmpDocs)
		if !containsSubstring(errs, "design document") {
			t.Fatalf("expected reference-style design-doc link failure, got: %v", errs)
		}
	})

	t.Run("multiline reference-style design link is rejected", func(t *testing.T) {
		usagePath := filepath.Join(tmpDocs, "usage.md")
		orig := readTextFile(t, usagePath)
		defer func() { _ = os.WriteFile(usagePath, []byte(orig), 0o644) }()

		mutated := orig + "\nRead the [design][record].\n\n[record]:\n  https://github.com/wyrd-company/gitpr/blob/main/docs/technical-designs/branch-based-pull-requests.yml\n"
		if err := os.WriteFile(usagePath, []byte(mutated), 0o644); err != nil {
			t.Fatal(err)
		}
		errs := validateDocsLinks(tmpDocs)
		if !containsSubstring(errs, "design document") {
			t.Fatalf("expected multiline reference-style design-doc link failure, got: %v", errs)
		}
	})

	t.Run("inline links with single-quoted and escaped titles are validated", func(t *testing.T) {
		usagePath := filepath.Join(tmpDocs, "usage.md")
		orig := readTextFile(t, usagePath)
		defer func() { _ = os.WriteFile(usagePath, []byte(orig), 0o644) }()

		mutated := orig + "\nSee [guide](reference.md#missing 'User\\'s guide') and [design](https://github.com/wyrd-company/gitpr/blob/main/docs/technical-designs/branch-based-pull-requests.yml 'Bob\\'s design notes').\n"
		if err := os.WriteFile(usagePath, []byte(mutated), 0o644); err != nil {
			t.Fatal(err)
		}
		errs := validateDocsLinks(tmpDocs)
		if !containsSubstring(errs, "unresolved fragment #missing") {
			t.Fatalf("expected escaped single-quoted broken fragment failure, got: %v", errs)
		}
		if !containsSubstring(errs, "design document") {
			t.Fatalf("expected escaped single-quoted design-doc link failure, got: %v", errs)
		}
	})

	t.Run("inline code spans (single-line, multiline, or split) do not satisfy asset usage", func(t *testing.T) {
		orphanPath := filepath.Join(tmpDocs, "assets", "code-only.txt")
		if err := os.WriteFile(orphanPath, []byte("code-only\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Remove(orphanPath) }()

		manifestPath := filepath.Join(tmpDocs, "docs.yml")
		origManifest := readTextFile(t, manifestPath)
		defer func() { _ = os.WriteFile(manifestPath, []byte(origManifest), 0o644) }()
		updatedManifest := strings.Replace(origManifest, "  - assets/social-image.png\n", "  - assets/social-image.png\n  - assets/code-only.txt\n", 1)
		if err := os.WriteFile(manifestPath, []byte(updatedManifest), 0o644); err != nil {
			t.Fatal(err)
		}

		usagePath := filepath.Join(tmpDocs, "usage.md")
		origUsage := readTextFile(t, usagePath)
		defer func() { _ = os.WriteFile(usagePath, []byte(origUsage), 0o644) }()

		cases := []string{
			"\nLiteral `[Download](assets/code-only.txt)` syntax.\n",
			"\nWrapped `literal\n[Download](assets/code-only.txt)` syntax.\n",
			"\nSeparated [Download]`code`(assets/code-only.txt) syntax.\n",
		}
		for _, extra := range cases {
			if err := os.WriteFile(usagePath, []byte(origUsage+extra), 0o644); err != nil {
				t.Fatal(err)
			}
			errs := validateDocsAssets(tmpDocs)
			if !containsSubstring(errs, "unused asset") {
				t.Fatalf("expected %q not to satisfy asset usage, got: %v", extra, errs)
			}
		}
	})

	t.Run("unused reference definition does not satisfy asset usage", func(t *testing.T) {
		orphanPath := filepath.Join(tmpDocs, "assets", "orphan.txt")
		if err := os.WriteFile(orphanPath, []byte("orphan\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Remove(orphanPath) }()

		manifestPath := filepath.Join(tmpDocs, "docs.yml")
		origManifest := readTextFile(t, manifestPath)
		defer func() { _ = os.WriteFile(manifestPath, []byte(origManifest), 0o644) }()
		updatedManifest := strings.Replace(origManifest, "  - assets/social-image.png\n", "  - assets/social-image.png\n  - assets/orphan.txt\n", 1)
		if err := os.WriteFile(manifestPath, []byte(updatedManifest), 0o644); err != nil {
			t.Fatal(err)
		}

		usagePath := filepath.Join(tmpDocs, "usage.md")
		origUsage := readTextFile(t, usagePath)
		defer func() { _ = os.WriteFile(usagePath, []byte(origUsage), 0o644) }()
		if err := os.WriteFile(usagePath, []byte(origUsage+"\n[download]: assets/orphan.txt\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		errs := validateDocsAssets(tmpDocs)
		if !containsSubstring(errs, "unused asset") {
			t.Fatalf("expected unused reference definition to fail asset usage, got: %v", errs)
		}
	})

	t.Run("nested page missing nav and with broken link is rejected", func(t *testing.T) {
		nestedDir := filepath.Join(tmpDocs, "guides")
		if err := os.MkdirAll(nestedDir, 0o755); err != nil {
			t.Fatal(err)
		}
		nestedPath := filepath.Join(nestedDir, "extra.md")
		content := "---\nproduct: gitpr\ntitle: Extra\n---\n\nSee [broken](missing.md).\n"
		if err := os.WriteFile(nestedPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.RemoveAll(nestedDir) }()

		navErrs := validateDocsNavigation(tmpDocs)
		if !containsSubstring(navErrs, "guides/extra.md") {
			t.Fatalf("expected nested page missing from nav to fail, got: %v", navErrs)
		}
		linkErrs := validateDocsLinks(tmpDocs)
		if !containsSubstring(linkErrs, "broken relative link") {
			t.Fatalf("expected broken link in nested page to fail, got: %v", linkErrs)
		}
	})
}

func TestUserDocsTutorialAndQuickstartExecuteCleanly(t *testing.T) {
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "gitpr")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build gitpr: %s: %v", out, err)
	}

	env := append([]string{}, os.Environ()...)
	env = append(env,
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_AUTHOR_NAME=Tutorial User",
		"GIT_AUTHOR_EMAIL=tutorial@example.invalid",
		"GIT_COMMITTER_NAME=Tutorial User",
		"GIT_COMMITTER_EMAIL=tutorial@example.invalid",
	)

	t.Run("getting-started tutorial", func(t *testing.T) {
		src := readTextFile(t, filepath.Join("..", "..", "docs", "user", "getting-started.md"))
		blocks := extractShellBlocks(src, "sh")
		if len(blocks) < 2 {
			t.Fatal("docs/user/getting-started.md contains too few sh code blocks")
		}
		// Insert state assertions right before the final cleanup block so a broken
		// verification step or unmerged branch fails this test.
		cleanupBlock := blocks[len(blocks)-1]
		verifyProbe := strings.Join([]string{
			`MAIN_HEAD=$(git -C "$TUTORIAL_DIR/main" rev-parse refs/heads/main)`,
			`test "$MAIN_HEAD" = "$SRC"`,
			`MERGED_LIST=$(gitpr list --state merged)`,
			`printf '%s\n' "$MERGED_LIST" | grep -q "$PR_ID"`,
			`printf '%s\n' "$MERGED_LIST" | grep -q "merged"`,
			`HEAD_SUBJECT=$(git -C "$TUTORIAL_DIR/main" log -1 --format=%s)`,
			`test "$HEAD_SUBJECT" = "Add prep step"`,
			`SAVED_TUTORIAL_DIR="$TUTORIAL_DIR"`,
		}, "\n")
		postCleanupCheck := `test ! -e "$SAVED_TUTORIAL_DIR"`

		// Also capture the documented verification block's list and log commands
		// separately so a broken `git log` cannot pass by matching the PR title in `gitpr list`.
		verifyIdx := -1
		for i, blk := range blocks {
			if strings.Contains(blk, "gitpr list --state merged") && strings.Contains(blk, "git log --oneline") {
				verifyIdx = i
				break
			}
		}
		if verifyIdx < 0 {
			t.Fatal("docs/user/getting-started.md missing verification block with `gitpr list --state merged` and `git log --oneline`")
		}
		var verifyLines []string
		for _, line := range strings.Split(blocks[verifyIdx], "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			verifyLines = append(verifyLines, trimmed)
		}
		if len(verifyLines) < 2 {
			t.Fatalf("expected separate list and log lines in tutorial verification block, got: %q", blocks[verifyIdx])
		}
		instrumented := append([]string(nil), blocks[:len(blocks)-1]...)
		instrumented[verifyIdx] = strings.Join([]string{
			`VERIFY_LIST_OUT=$(` + verifyLines[0] + `)`,
			`printf '%s\n' "$VERIFY_LIST_OUT"`,
			`printf '%s\n' "$VERIFY_LIST_OUT" | grep -q "$PR_ID"`,
			`printf '%s\n' "$VERIFY_LIST_OUT" | grep -q "merged"`,
			`VERIFY_LOG_OUT=$(` + verifyLines[1] + `)`,
			`printf '%s\n' "$VERIFY_LOG_OUT"`,
			`printf '%s\n' "$VERIFY_LOG_OUT" | grep -q "Add prep step"`,
		}, "\n")

		script := "set -euo pipefail\n" + strings.Join(instrumented, "\n") + "\n" + verifyProbe + "\n" + cleanupBlock + "\n" + postCleanupCheck + "\n"
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("getting-started tutorial failed:\n%s\nerr: %v", out, err)
		}
		for _, want := range []string{
			"Created PR ",
			"Approved PR ",
			"Merged PR ",
			"# Add prep step",
			"`accepted`",
			"`resolved`",
			"## Record History",
		} {
			if !strings.Contains(string(out), want) {
				t.Errorf("tutorial output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("README quickstart", func(t *testing.T) {
		src := readTextFile(t, filepath.Join("..", "..", "README.md"))
		_, after, ok := strings.Cut(src, "## Quickstart")
		if !ok {
			t.Fatal("README.md missing ## Quickstart section")
		}
		section, _, _ := strings.Cut(after, "\n## ")
		blocks := extractShellBlocks(section, "sh")
		if len(blocks) == 0 {
			t.Fatal("README.md Quickstart contains no sh code blocks")
		}
		body := strings.Join(blocks, "\n")
		cleanupLine := `cd / && rm -rf "$QUICKSTART_DIR"`
		beforeCleanup, afterCleanup, ok := strings.Cut(body, cleanupLine)
		if !ok {
			t.Fatalf("README.md Quickstart missing expected cleanup line %q", cleanupLine)
		}
		verifyProbe := strings.Join([]string{
			`MAIN_HEAD=$(git -C "$QUICKSTART_DIR/main" rev-parse refs/heads/main)`,
			`test "$MAIN_HEAD" = "$SRC"`,
			`MERGED_LIST=$(gitpr list --state merged)`,
			`printf '%s\n' "$MERGED_LIST" | grep -q "$PR_ID"`,
			`printf '%s\n' "$MERGED_LIST" | grep -q "merged"`,
			`SAVED_QS_DIR="$QUICKSTART_DIR"`,
		}, "\n")
		script := "set -euo pipefail\n" + beforeCleanup + "\n" + verifyProbe + "\n" + cleanupLine + afterCleanup + "\ntest ! -e \"$SAVED_QS_DIR\"\n"
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("README quickstart failed:\n%s\nerr: %v", out, err)
		}
		for _, want := range []string{
			"Created PR ",
			"Approved PR ",
			"Merged PR ",
			"# Update greeting",
			"`accepted`",
		} {
			if !strings.Contains(string(out), want) {
				t.Errorf("quickstart output missing %q:\n%s", want, out)
			}
		}
	})
}

func validateDocsNavigation(docsDir string) []string {
	var errs []string
	manifest, err := loadDocsManifestErr(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	product, ok := manifest.Products["gitpr"]
	if !ok {
		return []string{"docs/user/docs.yml missing products.gitpr"}
	}
	if len(product.Nav) == 0 {
		return []string{"docs/user/docs.yml missing products.gitpr.nav"}
	}

	pages, err := walkUserMarkdownPages(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	slugToPath := make(map[string]string, len(pages))
	for _, relPath := range pages {
		slug := strings.TrimSuffix(filepath.Base(relPath), ".md")
		if existing, dup := slugToPath[slug]; dup {
			errs = append(errs, "duplicate page slug "+slug+" from "+existing+" and "+relPath)
		}
		slugToPath[slug] = relPath

		data, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(relPath)))
		if err != nil {
			errs = append(errs, "read "+relPath+": "+err.Error())
			continue
		}
		fm, err := parseFrontMatterErr(relPath, string(data))
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if fm.Product != "gitpr" {
			errs = append(errs, relPath+" front matter product = "+fm.Product+", want gitpr")
		}
		if strings.TrimSpace(fm.Title) == "" {
			errs = append(errs, relPath+" front matter title is empty")
		}
	}

	seenInNav := make(map[string]int)
	for _, section := range product.Nav {
		if strings.TrimSpace(section.Section) == "" {
			errs = append(errs, "docs/user/docs.yml has a nav section with empty name")
		}
		if len(section.Groups) == 0 {
			errs = append(errs, "nav section "+section.Section+" has no groups")
		}
		for _, group := range section.Groups {
			if strings.TrimSpace(group.Group) == "" {
				errs = append(errs, "nav section "+section.Section+" has a group with empty name")
			}
			if len(group.Pages) == 0 {
				errs = append(errs, "nav group "+section.Section+"/"+group.Group+" has no pages")
			}
			for _, slug := range group.Pages {
				seenInNav[slug]++
				if _, exists := slugToPath[slug]; !exists {
					errs = append(errs, "nav lists unknown page slug "+slug)
				}
			}
		}
	}

	for slug, count := range seenInNav {
		if count > 1 {
			errs = append(errs, "nav lists page slug "+slug+" multiple times; every page must appear once")
		}
	}
	for slug, relPath := range slugToPath {
		if seenInNav[slug] == 0 {
			errs = append(errs, "docs/user/"+relPath+" is not listed in products.gitpr.nav")
		}
	}
	return errs
}

func validateDocsLinks(docsDir string) []string {
	var errs []string
	manifest, err := loadDocsManifestErr(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	declaredAssets := make(map[string]bool, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		declaredAssets[filepath.ToSlash(filepath.Clean(asset))] = true
	}

	pages, err := walkUserMarkdownPages(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	pageHeadings := make(map[string]map[string]bool, len(pages))
	for _, relPath := range pages {
		data, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(relPath)))
		if err != nil {
			errs = append(errs, "read "+relPath+": "+err.Error())
			continue
		}
		pageHeadings[relPath] = collectHeadingAnchors(string(data))
	}

	for _, relPath := range pages {
		data, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(relPath)))
		if err != nil {
			continue
		}
		allTargets, _ := extractMarkdownTargets(string(data))
		for _, target := range allTargets {
			if msg := checkUserDocLinkErr(docsDir, relPath, target, pageHeadings, declaredAssets); msg != "" {
				errs = append(errs, msg)
			}
		}
	}
	return errs
}

func validateDocsAssets(docsDir string) []string {
	var errs []string
	manifest, err := loadDocsManifestErr(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	product := manifest.Products["gitpr"]

	usedByProductFields := make(map[string]bool)
	for _, p := range []string{product.Logo, product.LogoDark, product.Favicon, product.SocialImage} {
		if strings.TrimSpace(p) != "" {
			usedByProductFields[filepath.ToSlash(filepath.Clean(p))] = true
		}
	}
	for _, m := range product.Media {
		if strings.TrimSpace(m.Src) != "" {
			usedByProductFields[filepath.ToSlash(filepath.Clean(m.Src))] = true
		}
	}

	pages, err := walkUserMarkdownPages(docsDir)
	if err != nil {
		return []string{err.Error()}
	}
	usedByPages := make(map[string]bool)
	for _, relPath := range pages {
		data, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(relPath)))
		if err != nil {
			continue
		}
		_, renderedTargets := extractMarkdownTargets(string(data))
		for _, target := range renderedTargets {
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
				continue
			}
			pathPart, _, _ := strings.Cut(target, "#")
			if pathPart == "" || strings.HasSuffix(pathPart, ".md") {
				continue
			}
			rel := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(relPath), pathPart)))
			usedByPages[rel] = true
		}
	}

	for _, rawAsset := range manifest.Assets {
		asset := filepath.ToSlash(filepath.Clean(rawAsset))
		diskPath := filepath.Join(docsDir, filepath.FromSlash(asset))
		if _, err := os.Stat(diskPath); err != nil {
			errs = append(errs, "docs/user/docs.yml declares missing asset "+rawAsset+": "+err.Error())
			continue
		}
		if !usedByPages[asset] && !usedByProductFields[asset] {
			errs = append(errs, "docs/user/docs.yml declares unused asset \""+rawAsset+"\": link it from a docs/user page or reference it in products.gitpr")
		}
	}
	return errs
}

func loadDocsManifestErr(docsDir string) (docsManifest, error) {
	data, err := os.ReadFile(filepath.Join(docsDir, "docs.yml"))
	if err != nil {
		return docsManifest{}, err
	}
	var m docsManifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return docsManifest{}, err
	}
	return m, nil
}

func walkUserMarkdownPages(docsDir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(docsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, err := filepath.Rel(docsDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "CHANGELOG.md" {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func readTextFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func parseFrontMatterErr(name, content string) (pageFrontMatter, error) {
	if !strings.HasPrefix(content, "---\n") {
		return pageFrontMatter{}, os.ErrInvalid
	}
	rest := strings.TrimPrefix(content, "---\n")
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return pageFrontMatter{}, os.ErrInvalid
	}
	var fm pageFrontMatter
	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		return pageFrontMatter{}, err
	}
	return fm, nil
}

var (
	inlineLinkRE    = regexp.MustCompile(`!?\[[^\]]*\]\((?:<([^>]+)>|([^)\s]+))(?:[ \t]+(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\((?:\\.|[^)\\])*\)))?[ \t]*\)`)
	refDefInlineRE  = regexp.MustCompile(`^[ ]{0,3}\[([^\]]+)\]:[ \t]*(?:<([^>]+)>|(\S+))`)
	refDefLabelOnly = regexp.MustCompile(`^[ ]{0,3}\[([^\]]+)\]:[ \t]*$`)
	refDefDestLine  = regexp.MustCompile(`^[ \t]*(?:<([^>]+)>|(\S+))`)
	autolinkRE      = regexp.MustCompile(`<(https?://[^>\s]+)>`)
	refLinkUsageRE  = regexp.MustCompile(`!?\[([^\]]+)\]\[([^\]]*)\]`)
	shortcutRefRE   = regexp.MustCompile(`!?\[([^\]]+)\]`)
)

// stripInlineCodeSpans replaces CommonMark inline backtick code spans (including
// multiline spans) with spaces while preserving line breaks, so literal syntax
// inside code is ignored and adjacent tokens on either side never merge.
func stripInlineCodeSpans(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	for i < len(text) {
		if text[i] != '`' {
			b.WriteByte(text[i])
			i++
			continue
		}
		j := i
		for j < len(text) && text[j] == '`' {
			j++
		}
		delim := text[i:j]
		// Find exact matching backtick run (not part of a longer run).
		searchFrom := j
		matched := -1
		for searchFrom < len(text) {
			idx := strings.Index(text[searchFrom:], delim)
			if idx < 0 {
				break
			}
			pos := searchFrom + idx
			beforeOK := pos == 0 || text[pos-1] != '`'
			afterOK := pos+len(delim) == len(text) || text[pos+len(delim)] != '`'
			if beforeOK && afterOK {
				matched = pos
				break
			}
			searchFrom = pos + 1
		}
		if matched < 0 {
			b.WriteString(delim)
			i = j
			continue
		}
		// Replace the code span with spaces, preserving newlines so line numbers remain aligned.
		spanEnd := matched + len(delim)
		b.WriteByte(' ')
		for k := i; k < spanEnd; k++ {
			if text[k] == '\n' {
				b.WriteByte('\n')
			}
		}
		i = spanEnd
	}
	return b.String()
}

// extractMarkdownTargets returns (allTargets, renderedTargets) outside fenced
// code blocks. allTargets includes every inline link/image, autolink, reference
// link definition (single-line and multiline), and resolved reference link so
// forbidden destinations cannot hide in unused definitions. renderedTargets
// includes only links/images actually rendered on the page (excluding unused
// reference definitions) for asset-usage ownership checks.
func extractMarkdownTargets(content string) ([]string, []string) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	defs := make(map[string]string)
	defLines := make(map[int]bool)
	var allTargets []string
	var renderedTargets []string

	// First pass: collect single-line and multiline CommonMark reference definitions.
	inFence := false
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := refDefInlineRE.FindStringSubmatch(lines[i]); len(m) >= 4 {
			key := strings.ToLower(strings.TrimSpace(m[1]))
			url := m[2]
			if url == "" {
				url = m[3]
			}
			defs[key] = url
			defLines[i] = true
			allTargets = append(allTargets, url)
			continue
		}
		if m := refDefLabelOnly.FindStringSubmatch(lines[i]); len(m) >= 2 && i+1 < len(lines) {
			nextTrimmed := strings.TrimSpace(lines[i+1])
			if nextTrimmed != "" && !strings.HasPrefix(nextTrimmed, "```") {
				if dm := refDefDestLine.FindStringSubmatch(lines[i+1]); len(dm) >= 3 {
					key := strings.ToLower(strings.TrimSpace(m[1]))
					url := dm[1]
					if url == "" {
						url = dm[2]
					}
					defs[key] = url
					defLines[i] = true
					defLines[i+1] = true
					allTargets = append(allTargets, url)
					i++
				}
			}
		}
	}

	// Second pass: strip inline code spans across non-fenced text (handling
	// multiline code spans without merging surrounding tokens), then extract
	// inline links, autolinks, and used reference links.
	var nonFenceLines []string
	inFence = false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			nonFenceLines = append(nonFenceLines, "")
			continue
		}
		if inFence || defLines[i] {
			nonFenceLines = append(nonFenceLines, "")
			continue
		}
		nonFenceLines = append(nonFenceLines, line)
	}
	cleanedText := stripInlineCodeSpans(strings.Join(nonFenceLines, "\n"))
	for _, cleanedLine := range strings.Split(cleanedText, "\n") {
		if cleanedLine == "" {
			continue
		}
		for _, m := range inlineLinkRE.FindAllStringSubmatch(cleanedLine, -1) {
			url := m[1]
			if url == "" {
				url = m[2]
			}
			allTargets = append(allTargets, url)
			renderedTargets = append(renderedTargets, url)
		}
		for _, m := range autolinkRE.FindAllStringSubmatch(cleanedLine, -1) {
			allTargets = append(allTargets, m[1])
			renderedTargets = append(renderedTargets, m[1])
		}
		for _, m := range refLinkUsageRE.FindAllStringSubmatch(cleanedLine, -1) {
			label := strings.ToLower(strings.TrimSpace(m[2]))
			if label == "" {
				label = strings.ToLower(strings.TrimSpace(m[1]))
			}
			if url, ok := defs[label]; ok {
				allTargets = append(allTargets, url)
				renderedTargets = append(renderedTargets, url)
			}
		}
		// Shortcut reference links: `[label]` not followed by `(` or `[`.
		stripped := inlineLinkRE.ReplaceAllString(cleanedLine, "")
		stripped = refLinkUsageRE.ReplaceAllString(stripped, "")
		for _, m := range shortcutRefRE.FindAllStringSubmatch(stripped, -1) {
			label := strings.ToLower(strings.TrimSpace(m[1]))
			if url, ok := defs[label]; ok {
				allTargets = append(allTargets, url)
				renderedTargets = append(renderedTargets, url)
			}
		}
	}

	return allTargets, renderedTargets
}

func extractShellBlocks(content, lang string) []string {
	var blocks []string
	var current []string
	inBlock := false
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !inBlock {
			if trimmed == "```"+lang {
				inBlock = true
				current = nil
			}
			continue
		}
		if trimmed == "```" {
			blocks = append(blocks, strings.Join(current, "\n"))
			inBlock = false
			continue
		}
		current = append(current, line)
	}
	return blocks
}

func collectHeadingAnchors(content string) map[string]bool {
	anchors := make(map[string]bool)
	counts := make(map[string]int)
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence || !strings.HasPrefix(trimmed, "#") {
			continue
		}
		text := strings.TrimLeft(trimmed, "#")
		if !strings.HasPrefix(text, " ") {
			continue
		}
		base := headingAnchor(strings.TrimSpace(text))
		if base == "" {
			continue
		}
		if n := counts[base]; n > 0 {
			anchors[base+"-"+string(rune('0'+n))] = true
		} else {
			anchors[base] = true
		}
		counts[base]++
	}
	return anchors
}

var forbiddenDesignLinkSubstrings = []string{
	"/docs/decisions/",
	"/docs/technical-designs/",
	"/docs/specifications/",
	"/docs/terms/",
	"/DESIGN.md",
	"../decisions/",
	"../technical-designs/",
	"../specifications/",
	"../terms/",
	"../../DESIGN.md",
}

func checkUserDocLinkErr(docsDir, sourceFile, target string, pageHeadings map[string]map[string]bool, declaredAssets map[string]bool) string {
	for _, forbidden := range forbiddenDesignLinkSubstrings {
		if strings.Contains(target, forbidden) {
			return sourceFile + " links to a builder/design document (\"" + target + "\"); published user docs must not link to design documents"
		}
	}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
		return ""
	}

	pathPart, fragment, hasFragment := strings.Cut(target, "#")
	targetFile := sourceFile
	if pathPart != "" {
		rel := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(sourceFile), pathPart)))
		if strings.HasPrefix(rel, "../") || rel == ".." {
			return sourceFile + " links outside docs/user/ via \"" + target + "\""
		}
		diskPath := filepath.Join(docsDir, filepath.FromSlash(rel))
		if _, err := os.Stat(diskPath); err != nil {
			return sourceFile + " has broken relative link \"" + target + "\": " + err.Error()
		}
		if !strings.HasSuffix(rel, ".md") && !declaredAssets[rel] {
			return sourceFile + " links asset \"" + rel + "\" which is not declared in docs/user/docs.yml assets"
		}
		targetFile = rel
	}

	if hasFragment && fragment != "" && strings.HasSuffix(targetFile, ".md") {
		anchors, ok := pageHeadings[targetFile]
		if !ok || !anchors[fragment] {
			return sourceFile + " has unresolved fragment #" + fragment + " in target " + targetFile
		}
	}
	return ""
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDir %s -> %s: %v", src, dst, err)
	}
}

func containsSubstring(items []string, sub string) bool {
	for _, item := range items {
		if strings.Contains(item, sub) {
			return true
		}
	}
	return false
}
