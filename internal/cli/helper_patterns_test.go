package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A browser compiles an input's pattern with the v flag, where a bare
// "-" at the end of a character class is an error: the browser then
// drops the pattern and takes any text.
func TestPagePatternsCompileInABrowser(t *testing.T) {
	pattern := regexp.MustCompile(`pattern[:=] *"((?:[^"\\]|\\.)*)"`)
	bare := regexp.MustCompile(`[^\\]-\]`)
	var files []string
	for _, glob := range []string{"../../helper/*.js", "../../helper/*/*.js", "../../helper/*/*.html", "../../helper/*/js/*.js"} {
		found, _ := filepath.Glob(glob)
		files = append(files, found...)
	}
	seen := 0
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range pattern.FindAllStringSubmatch(string(data), -1) {
			seen++
			if bare.MatchString(match[1]) {
				t.Errorf("%s: the pattern %s ends a class with a bare -; write \\-", file, match[1])
			}
		}
	}
	if seen < 4 {
		t.Fatalf("found %d patterns in %d files", seen, len(files))
	}
}
