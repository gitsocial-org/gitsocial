// edit_time_test.go - Tests of the author time of an edit of a memo
package memo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestMemoEdits_lastWriteIsLatest writes an edit of a memo and its retraction with no wait in the test, 3 times: the retraction is the latest version, and each version has a later second than the one before it and none is after the clock.
func TestMemoEdits_lastWriteIsLatest(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	repoDir, _, branch, err := ResolveTierTarget(ws, TierSession)
	if err != nil {
		t.Fatalf("ResolveTierTarget: %v", err)
	}
	tip := func() int64 { return testutil.TipAuthorTime(t, repoDir, branch) }
	subject := "An edited memo"
	for run := range 3 {
		created := CreateMemo(ws, "A memo", "", CreateMemoOptions{})
		if !created.Success {
			t.Fatalf("CreateMemo: %s", created.Error.Message)
		}
		times := append(make([]int64, 0, 3), tip())
		if r := EditMemo(ws, created.Data.ID, EditMemoOptions{Subject: &subject}); !r.Success {
			t.Fatalf("EditMemo: %s", r.Error.Message)
		}
		times = append(times, tip())
		if r := RetractMemo(ws, created.Data.ID); !r.Success {
			t.Fatalf("RetractMemo: %s", r.Error.Message)
		}
		times = append(times, tip())
		if got := GetSingleMemo(ws, created.Data.ID, nil); got.Success && !got.Data.IsRetracted {
			t.Errorf("run %d: memo = %+v, want the retraction as the latest version", run, got.Data)
		}
		testutil.CheckVersionTimes(t, "memo", times)
	}
}
