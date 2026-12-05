package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A link from one of the repository's pages to another of its files
// names a file that is there: a spec that moved between ideas and
// approved left links to where it was.
func TestDocLinksNameFilesThatAreThere(t *testing.T) {
	link := regexp.MustCompile(`\]\(([^)#\s]+\.md)(?:#[^)]*)?\)`)
	check := func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range link.FindAllStringSubmatch(string(data), -1) {
			if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "/") {
				continue // another site, or the guide's own address
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), m[1])); err != nil {
				t.Errorf("%s links to %s, which isn't there", strings.TrimPrefix(path, repoPath()+"/"), m[1])
			}
		}
	}
	check(repoPath("README.md"))
	filepath.WalkDir(repoPath("docs"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".md") {
			check(path)
		}
		return nil
	})
}

// site/llms.txt, the page for coding agents, names every page of the
// guide, and no page that isn't there.
func TestLLMsPageNamesEveryGuidePage(t *testing.T) {
	data, err := os.ReadFile(repoPath("site", "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	for _, m := range regexp.MustCompile(`https://hi5\.sh(/guide/[a-z0-9/-]*)`).FindAllStringSubmatch(string(data), -1) {
		at := strings.Trim(m[1], "/")
		page := ""
		for _, candidate := range []string{at + ".md", filepath.Join(at, "index.md")} {
			if _, err := os.Stat(repoPath("site", candidate)); err == nil {
				page = candidate
			}
		}
		if page == "" {
			t.Errorf("llms.txt names https://hi5.sh%s, and the guide has no such page", m[1])
		}
		named[page] = true
	}
	filepath.WalkDir(repoPath("site", "guide"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		page, _ := filepath.Rel(repoPath("site"), path)
		if page != "guide/index.md" && !named[page] { // the guide's first page is its menu
			t.Errorf("site/llms.txt doesn't name the guide's page %s", page)
		}
		return nil
	})
}

// The admin page's script is its parts in the order of their names, and
// each part after the first starts at a section's heading.
func TestAdminScriptIsItsPartsInOrder(t *testing.T) {
	entries, err := os.ReadDir(repoPath("helper", "admin", "js"))
	if err != nil || len(entries) < 2 {
		t.Fatal(err, len(entries))
	}
	var joined []byte
	for i, entry := range entries {
		data, err := os.ReadFile(repoPath("helper", "admin", "js", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && !strings.HasPrefix(string(data), `"use strict";`) {
			t.Errorf("%s is first and doesn't start the script", entry.Name())
		}
		if i > 0 && !strings.HasPrefix(string(data), "// ----") {
			t.Errorf("%s doesn't start at a section's heading", entry.Name())
		}
		if !regexp.MustCompile(`^\d\d-[a-z-]+\.js$`).MatchString(entry.Name()) {
			t.Errorf("%s: a part is named NN-name.js, so the order is plain", entry.Name())
		}
		joined = append(joined, data...)
	}
	if string(joined) != string(adminPageScript) {
		t.Fatal("the page's script isn't its parts in order")
	}
}
