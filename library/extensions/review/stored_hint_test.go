// stored_hint_test.go - Tests that a review edit carries a stored reference with its hint
package review

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestUpdateFeedback_keepsTheStoredHint checks that an edit of a feedback carries its pull-request reference with the stored hint, and with no hint for a stored hint out of the grammar of the spec, which protocol.ParseRef does not read.
func TestUpdateFeedback_keepsTheStoredHint(t *testing.T) {
	for hint, want := range map[string]string{"feature/x": "@feature/x\"", "feature+x": "\""} {
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "A remark", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		if err := cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`UPDATE review_items SET pull_request_branch = ? WHERE hash = ?`, hint, protocol.RefHash(created.Data.ID))
			return err
		}); err != nil {
			t.Fatalf("set the hint: %v", err)
		}
		content := "An edited remark"
		if res := UpdateFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdateFeedbackOptions{Content: &content}); !res.Success {
			t.Fatalf("UpdateFeedback() failed: %s", res.Error.Message)
		}
		res, err := git.ExecGit(dir, []string{"log", "-1", "--format=%B", "gitmsg/review"})
		if err != nil {
			t.Fatalf("git log: %v", err)
		}
		if want := `pull-request="#commit:` + protocol.RefHash(pr.Data.ID) + want; !strings.Contains(res.Stdout, want) {
			t.Errorf("hint %s: the edit is %q, want %s", hint, res.Stdout, want)
		}
	}
}

// TestUpdatePR_carriesStoredReferences checks that an edit of a pull request carries its depends-on and closes as the message writes them, with no lookup, also for a target that is not in the cache.
func TestUpdatePR_carriesStoredReferences(t *testing.T) {
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	const dependsOn, closes = "#commit:abcdefabcdef@feature+x", "#commit:fedcbafedcba@gitmsg/pm"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE review_items SET depends_on = ?, closes = ? WHERE hash = ?`, dependsOn, closes, protocol.RefHash(pr.Data.ID))
		return err
	}); err != nil {
		t.Fatalf("set the references: %v", err)
	}
	subject := "A renamed pull request"
	if res := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Subject: &subject}); !res.Success {
		t.Fatalf("UpdatePR() failed: %s", res.Error.Message)
	}
	res, err := git.ExecGit(dir, []string{"log", "-1", "--format=%B", "gitmsg/review"})
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	for _, want := range []string{`depends-on="` + dependsOn + `"`, `closes="` + closes + `"`} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("the edit is %q, want %s", res.Stdout, want)
		}
	}
}
