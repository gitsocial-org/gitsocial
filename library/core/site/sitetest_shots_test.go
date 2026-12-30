//go:build sitetest

// sitetest_shots_test.go - the render check of the repo-shape screenshots

package site

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// chromePath returns the Chrome chrome.js finds, or "" when there is none.
func chromePath(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("node", "-e", `process.stdout.write(require("./sitetest/chrome.js").find())`).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// TestSiteShapes screenshots every repo-shape route; shots.js fails when a page has no text, does not settle or is wider than its viewport.
func TestSiteShapes(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available")
	}
	if chromePath(t) == "" {
		t.Skip("chrome not available")
	}
	shots := t.TempDir()
	out, err := exec.Command("node", filepath.Join("sitetest", "shots.js"), shots).CombinedOutput()
	if err != nil {
		t.Fatalf("sitetest/shots.js: %v\n%s", err, out)
	}
	names, err := filepath.Glob(filepath.Join(shots, "*.png"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no screenshots in %s: %v", shots, err)
	}
}
