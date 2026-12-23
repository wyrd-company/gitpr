package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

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

	for _, cmd := range collectLeafCommands(newRootCmd()) {
		want := "### `" + cmd.CommandPath() + "`"
		if !strings.Contains(generated, want) {
			t.Errorf("generated reference missing command heading %s", want)
		}
	}
}

func TestUserDocsNavigationAndFrontMatter(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	manifest := loadDocsManifest(t, docsDir)

	product, ok := manifest.Products["gitpr"]
	if !ok {
		t.Fatal("docs/user/docs.yml missing products.gitpr")
	}
	if len(product.Nav) == 0 {
		t.Fatal("docs/user/docs.yml missing products.gitpr.nav")
	}

	entries, err := os.ReadDir(docsDir)
	if err != nil {
		t.Fatalf("read %s: %v", docsDir, err)
	}
	pagesOnDisk := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") || entry.Name() == "CHANGELOG.md" {
			continue
		}
		slug := strings.TrimSuffix(entry.Name(), ".md")
		pagesOnDisk[slug] = true

		content := readTextFile(t, filepath.Join(docsDir, entry.Name()))
		fm := parseFrontMatter(t, entry.Name(), content)
		if fm.Product != "gitpr" {
			t.Errorf("%s front matter product = %q, want %q", entry.Name(), fm.Product, "gitpr")
		}
		if strings.TrimSpace(fm.Title) == "" {
			t.Errorf("%s front matter title is empty", entry.Name())
		}
	}

	seenInNav := make(map[string]int)
	for _, section := range product.Nav {
		if strings.TrimSpace(section.Section) == "" {
			t.Error("docs/user/docs.yml has a nav section with empty name")
		}
		if len(section.Groups) == 0 {
			t.Errorf("nav section %q has no groups", section.Section)
		}
		for _, group := range section.Groups {
			if strings.TrimSpace(group.Group) == "" {
				t.Errorf("nav section %q has a group with empty name", section.Section)
			}
			if len(group.Pages) == 0 {
				t.Errorf("nav group %q/%q has no pages", section.Section, group.Group)
			}
			for _, slug := range group.Pages {
				seenInNav[slug]++
				if !pagesOnDisk[slug] {
					t.Errorf("nav lists unknown page slug %q (no %s.md in docs/user)", slug, slug)
				}
			}
		}
	}

	for slug, count := range seenInNav {
		if count > 1 {
			t.Errorf("nav lists page slug %q %d times; every page must appear once", slug, count)
		}
	}
	for slug := range pagesOnDisk {
		if seenInNav[slug] == 0 {
			t.Errorf("docs/user/%s.md is not listed in products.gitpr.nav", slug)
		}
	}
}

func TestUserDocsLinksAndDesignDocBan(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	manifest := loadDocsManifest(t, docsDir)

	declaredAssets := make(map[string]bool, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		declaredAssets[filepath.ToSlash(filepath.Clean(asset))] = true
	}

	pageHeadings := make(map[string]map[string]bool)
	pageFiles := listUserMarkdownPages(t, docsDir)
	for _, file := range pageFiles {
		pageHeadings[file] = collectHeadingAnchors(readTextFile(t, filepath.Join(docsDir, file)))
	}

	for _, file := range pageFiles {
		content := readTextFile(t, filepath.Join(docsDir, file))
		links := extractMarkdownLinks(content)
		for _, target := range links {
			checkUserDocLink(t, docsDir, file, target, pageHeadings, declaredAssets)
		}
	}
}

func TestUserDocsDeclaredAssetsAreUsed(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs", "user")
	manifest := loadDocsManifest(t, docsDir)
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

	usedByPages := make(map[string]bool)
	for _, file := range listUserMarkdownPages(t, docsDir) {
		content := readTextFile(t, filepath.Join(docsDir, file))
		for _, target := range extractMarkdownLinks(content) {
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
				continue
			}
			pathPart, _, _ := strings.Cut(target, "#")
			if pathPart == "" || strings.HasSuffix(pathPart, ".md") {
				continue
			}
			rel := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(file), pathPart)))
			usedByPages[rel] = true
		}
	}

	for _, rawAsset := range manifest.Assets {
		asset := filepath.ToSlash(filepath.Clean(rawAsset))
		diskPath := filepath.Join(docsDir, filepath.FromSlash(asset))
		if _, err := os.Stat(diskPath); err != nil {
			t.Errorf("docs/user/docs.yml declares missing asset %q: %v", rawAsset, err)
			continue
		}
		if !usedByPages[asset] && !usedByProductFields[asset] {
			t.Errorf("docs/user/docs.yml declares unused asset %q: link it from a docs/user page or reference it in products.gitpr", rawAsset)
		}
	}
}

func loadDocsManifest(t *testing.T, docsDir string) docsManifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(docsDir, "docs.yml"))
	if err != nil {
		t.Fatalf("read docs/user/docs.yml: %v", err)
	}
	var m docsManifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse docs/user/docs.yml: %v", err)
	}
	return m
}

func listUserMarkdownPages(t *testing.T, docsDir string) []string {
	t.Helper()
	entries, err := os.ReadDir(docsDir)
	if err != nil {
		t.Fatalf("read %s: %v", docsDir, err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") || entry.Name() == "CHANGELOG.md" {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Strings(files)
	return files
}

func readTextFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func parseFrontMatter(t *testing.T, name, content string) pageFrontMatter {
	t.Helper()
	if !strings.HasPrefix(content, "---\n") {
		t.Fatalf("%s missing YAML front matter", name)
	}
	rest := strings.TrimPrefix(content, "---\n")
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		t.Fatalf("%s has unterminated YAML front matter", name)
	}
	var fm pageFrontMatter
	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		t.Fatalf("%s invalid front matter: %v", name, err)
	}
	return fm
}

var markdownLinkRE = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

func extractMarkdownLinks(content string) []string {
	var links []string
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range markdownLinkRE.FindAllStringSubmatch(line, -1) {
			if len(match) >= 2 {
				links = append(links, match[1])
			}
		}
	}
	return links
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

func checkUserDocLink(t *testing.T, docsDir, sourceFile, target string, pageHeadings map[string]map[string]bool, declaredAssets map[string]bool) {
	t.Helper()
	for _, forbidden := range forbiddenDesignLinkSubstrings {
		if strings.Contains(target, forbidden) {
			t.Errorf("%s links to a builder/design document (%q); published user docs must not link to design documents", sourceFile, target)
			return
		}
	}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
		return
	}

	pathPart, fragment, hasFragment := strings.Cut(target, "#")
	targetFile := sourceFile
	if pathPart != "" {
		rel := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(sourceFile), pathPart)))
		if strings.HasPrefix(rel, "../") || rel == ".." {
			t.Errorf("%s links outside docs/user/ via %q", sourceFile, target)
			return
		}
		diskPath := filepath.Join(docsDir, filepath.FromSlash(rel))
		if _, err := os.Stat(diskPath); err != nil {
			t.Errorf("%s has broken relative link %q: %v", sourceFile, target, err)
			return
		}
		if !strings.HasSuffix(rel, ".md") && !declaredAssets[rel] {
			t.Errorf("%s links asset %q which is not declared in docs/user/docs.yml assets", sourceFile, rel)
		}
		targetFile = rel
	}

	if hasFragment && fragment != "" && strings.HasSuffix(targetFile, ".md") {
		anchors, ok := pageHeadings[targetFile]
		if !ok || !anchors[fragment] {
			t.Errorf("%s has unresolved fragment #%s in target %s", sourceFile, fragment, targetFile)
		}
	}
}
