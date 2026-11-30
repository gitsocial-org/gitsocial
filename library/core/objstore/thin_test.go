// thin_test.go - Tests for the push relationship that a thin fork reads from git config
package objstore

import (
	"path/filepath"
	"testing"
)

// TestThinRelationship_noUserInformation: an upstream that older code stored with user information is read, published and printed with none.
func TestThinRelationship_noUserInformation(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "config", "remote.origin."+ThinConfigKey, "true")
	gitRun(t, dir, "config", "remote.origin."+UpstreamConfigKey, "https://user:tok@example.invalid/o/r.git")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	if thin, url := thinRelationship("origin"); !thin || url != "https://example.invalid/o/r.git" {
		t.Errorf("thinRelationship() = %v, %q, want thin against the upstream with no user information", thin, url)
	}
}
