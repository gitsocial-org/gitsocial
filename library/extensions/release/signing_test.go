// signing_test.go - Tests of a locked key before the artifact push, which uploads before it edits the release record
package release

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestArtifactsPush_lockedKeyUploadsNothing: with a locked key, release artifacts push gives the error of the signature before it uploads an object or edits the release record.
func TestArtifactsPush_lockedKeyUploadsNothing(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	testutil.SSHSigner(t, workdir, "secret")
	releaseTip, _ := git.ReadRef(workdir, ReleaseBranch)
	file := writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")
	res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{file}, "site")
	if res.Success || !strings.Contains(res.Error.Message, git.ErrSign.Error()) {
		t.Fatalf("PushArtifacts with a locked key = %+v, want the error of the signature", res.Error)
	}
	stub.mu.Lock()
	uploaded := len(stub.objs)
	stub.mu.Unlock()
	if uploaded != 0 {
		t.Errorf("the bucket has %d objects, want none", uploaded)
	}
	if tip, _ := git.ReadRef(workdir, ReleaseBranch); tip != releaseTip {
		t.Errorf("the release branch moved from %s to %s", releaseTip, tip)
	}
}
