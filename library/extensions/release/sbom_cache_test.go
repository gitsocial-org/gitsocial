// sbom_cache_test.go - The SBOM summary of an LFS object that is not local
package release

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestGetSBOMSummary_lfsObjectNotLocal: an SBOM whose LFS object is not in the clone has no summary and the error says so, with no parse of the pointer.
func TestGetSBOMSummary_lfsObjectNotLocal(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("ab", 32) + "\nsize 1234\n"
	if _, err := git.CommitFiles(workdir, "refs/gitmsg/release/2.0.0/artifacts", "Add artifacts", map[string][]byte{"sbom.spdx.json": []byte(pointer)}); err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	summary, err := GetSBOMSummary(ws, ws.RepoURL, "2.0.0", "v2.0.0", "sbom.spdx.json", "")
	if summary != nil || err == nil || strings.Contains(err.Error(), "parse") || !strings.Contains(err.Error(), "not available") {
		t.Errorf("GetSBOMSummary of a pointer = %+v, %v, want no summary and a not available error", summary, err)
	}
}
