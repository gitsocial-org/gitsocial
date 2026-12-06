// artifacts_lfs_test.go - Tests for the scan of the artifact refs that hold an LFS pointer
package release

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// commitArtifactRef writes an artifact ref of a version with one LFS pointer and two small files.
func commitArtifactRef(t *testing.T, workdir, version, oid string) {
	t.Helper()
	files := map[string][]byte{
		"app.bin":    git.FormatLFSPointer(oid, 5<<20),
		"notes.txt":  []byte("notes of " + version),
		"SHA256SUMS": []byte(oid + "  app.bin\n"),
	}
	if _, err := git.CommitFiles(workdir, artifactRefName(version), "Add artifacts for "+version, files); err != nil {
		t.Fatalf("commit artifact ref %s: %v", version, err)
	}
}

// scanProcesses returns the result of ArtifactLFSRefs and the count of git processes that it starts.
func scanProcesses(t *testing.T, ws gitmsg.Workspace) ([]string, int, int) {
	t.Helper()
	processes := 0
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		processes++
		return git.DefaultExec(ctx, dir, args)
	})
	defer restore()
	refs, count := ArtifactLFSRefs(ws)
	return refs, count, processes
}

// TestArtifactLFSRefs_processesDoNotGrowWithTheRefs: the scan starts the same count of git processes for 1 artifact ref and for 30.
func TestArtifactLFSRefs_processesDoNotGrowWithTheRefs(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	commitArtifactRef(t, workdir, "1.0.0", strings.Repeat("a", 64))
	refs, count, one := scanProcesses(t, ws)
	if len(refs) != 1 || count != 1 {
		t.Fatalf("ArtifactLFSRefs() = %v, %d, want one ref and one object", refs, count)
	}
	for i := 2; i <= 30; i++ {
		commitArtifactRef(t, workdir, fmt.Sprintf("%d.0.0", i), fmt.Sprintf("%064x", i))
	}
	refs, count, thirty := scanProcesses(t, ws)
	if len(refs) != 30 || count != 30 {
		t.Fatalf("ArtifactLFSRefs() = %d refs, %d objects, want 30 and 30", len(refs), count)
	}
	if thirty != one {
		t.Errorf("git processes of the scan = %d for 30 refs, %d for 1 ref, want the same count", thirty, one)
	}
}

// TestArtifactLFSRefs_nameThatGitQuotes: a pointer whose file name git quotes is found, and a ref with no pointer is not given.
func TestArtifactLFSRefs_nameThatGitQuotes(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	pointer := git.FormatLFSPointer(strings.Repeat("c", 64), 5<<20)
	if _, err := git.CommitFiles(workdir, artifactRefName("1.0.0"), "a", map[string][]byte{"app-ä \"x\".bin": pointer}); err != nil {
		t.Fatal(err)
	}
	if _, err := git.CommitFiles(workdir, artifactRefName("2.0.0"), "b", map[string][]byte{"small.txt": []byte("small")}); err != nil {
		t.Fatal(err)
	}
	if _, err := git.CommitFiles(workdir, "refs/gitmsg/release/notes", "c", map[string][]byte{"app.bin": pointer}); err != nil {
		t.Fatal(err)
	}
	refs, count := ArtifactLFSRefs(gitmsg.ReadWorkspace(workdir))
	if strings.Join(refs, " ") != artifactRefName("1.0.0") || count != 1 {
		t.Errorf("ArtifactLFSRefs() = %v, %d, want [%s], 1", refs, count, artifactRefName("1.0.0"))
	}
}
