// edit_time_test.go - Tests of the author time of an edit of a release
package release

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestReleaseEdits_lastWriteIsLatest writes two edits of a release with no wait in the test, 3 times: the body of the last edit is the latest version, and each version has a later second than the one before it and none is after the clock.
func TestReleaseEdits_lastWriteIsLatest(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	branch := gitmsg.GetExtBranch(workdir, "release")
	first, second := "First edit", "Second edit"
	for run := range 3 {
		created := CreateRelease(gitmsg.ReadWorkspace(workdir), "A release", "", CreateReleaseOptions{Tag: "t", AllowDuplicate: true})
		if !created.Success {
			t.Fatalf("CreateRelease: %s", created.Error.Message)
		}
		times := append(make([]int64, 0, 3), testutil.TipAuthorTime(t, workdir, branch))
		for _, body := range []string{first, second} {
			if r := EditRelease(gitmsg.ReadWorkspace(workdir), created.Data.ID, EditReleaseOptions{Body: &body}); !r.Success {
				t.Fatalf("EditRelease: %s", r.Error.Message)
			}
			times = append(times, testutil.TipAuthorTime(t, workdir, branch))
		}
		if got := GetSingleRelease(gitmsg.ReadWorkspace(workdir), created.Data.ID); !got.Success || got.Data.Body != second {
			t.Errorf("run %d: release body = %q, want %q of the last edit", run, got.Data.Body, second)
		}
		testutil.CheckVersionTimes(t, "release", times)
	}
}
