// form_pr_test.go - The pull request edit form reports a failed load before going back, and sends only the branches that the user changed
package tuireview

import (
	"errors"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPREditFormLoadFailureSurfaces checks that the edit form says why it bounced back.
func TestPREditFormLoadFailureSurfaces(t *testing.T) {
	view := newPREditFormView(t.TempDir())
	state := &tuicore.State{}
	view.Update(prEditFormLoadedMsg{Err: errors.New("pull request not found")}, state)
	if state.Message != "pull request not found" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
}

// formTestRepo returns a git repository with one commit and origin set to originURL.
func formTestRepo(t *testing.T, originURL string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "form-test@example.com"},
		{"config", "user.name", "Form Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"remote", "add", "origin", originURL},
	} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

// TestPREditForm_adoptingEditKeepsHead edits the subject of a registered fork's pull request through the form: the edit adopts it, and the head of the copy keeps the URL of the fork.
func TestPREditForm_adoptingEditKeepsHead(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	fork := formTestRepo(t, "https://forge.example/fork/app.git")
	forkURL := gitmsg.ReadWorkspace(fork).RepoURL
	created := review.CreatePR(gitmsg.ReadWorkspace(fork), "Fork work", "", review.CreatePROptions{
		Base: string(gitmsg.ReadWorkspace(workspace).RepoURL + "#branch:main"), BaseTip: "abcdef012345",
		Head: "feature", HeadTip: "0123456789ab",
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if err := gitmsg.AddFork(workspace, string(forkURL)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	form := newPREditForm(workspace, created.Data, prFormDataMsg{})
	form.data.Subject = "Fork work, edited"
	msg, ok := form.updatePRFromForm()().(prUpdatedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("updatePRFromForm = %+v, want a pull request", msg)
	}
	if want := forkURL + "#branch:feature"; protocol.RepoID(msg.PR.Head) != want || msg.PR.Repository != gitmsg.ReadWorkspace(workspace).RepoURL {
		t.Errorf("the copy has head %q in %s, want %q in the workspace", msg.PR.Head, msg.PR.Repository, want)
	}
	if msg.PR.Base != "#branch:main" || msg.PR.Subject != "Fork work, edited" {
		t.Errorf("the copy has base %q and subject %q, want #branch:main and the new subject", msg.PR.Base, msg.PR.Subject)
	}
}

// TestPRCreatedText_namesTheTarget names the repository of the base in the status line of a new pull request.
func TestPRCreatedText_namesTheTarget(t *testing.T) {
	const own = "https://forge.example/fork/app"
	for base, want := range map[string]string{
		"#branch:main": "Created: Fix, for " + own,
		"https://forge.example/team/app#branch:main": "Created: Fix, for https://forge.example/team/app",
		"": "Created: Fix",
	} {
		if got := prCreatedText(review.PullRequest{ItemHead: resolve.ItemHead{Subject: "Fix", Repository: own}, Base: base}); got != want {
			t.Errorf("base %q: %q, want %q", base, got, want)
		}
	}
}

// TestPREditForm_startsWithTheReference starts the base and the head of the edit form with the reference, not with its label, and a relative branch with its name.
func TestPREditForm_startsWithTheReference(t *testing.T) {
	const base, head = "https://forge.example/team/app#branch:main", "https://forge.example/fork/app#branch:feature"
	for _, pr := range []review.PullRequest{
		{ItemHead: resolve.ItemHead{Repository: "https://forge.example/fork/app"}, Base: base, Head: head},
		{ItemHead: resolve.ItemHead{Repository: "https://forge.example/fork/app"}, Base: "#branch:main", Head: "#branch:feature"},
	} {
		form := newPREditForm(t.TempDir(), pr, prFormDataMsg{})
		wantBase, wantHead := pr.Base, pr.Head
		if pr.Base == "#branch:main" {
			wantBase, wantHead = "main", "feature"
		}
		if firstSliceVal(form.data.Base) != wantBase || firstSliceVal(form.data.Head) != wantHead || form.editBase != wantBase || form.editHead != wantHead {
			t.Errorf("the form starts with base %v and head %v, want %q and %q", form.data.Base, form.data.Head, wantBase, wantHead)
		}
	}
}

// TestPRForm_closesChoicesOfTheWorkspace loads the choices of the closes field: the open issue of the workspace, and not the open issue of another repository of the cache.
func TestPRForm_closesChoicesOfTheWorkspace(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	other := formTestRepo(t, "https://forge.example/other/app.git")
	for dir, subject := range map[string]string{workspace: "Own issue", other: "Other issue"} {
		if res := pm.CreateIssue(gitmsg.ReadWorkspace(dir), subject, "", pm.CreateIssueOptions{}); !res.Success {
			t.Fatalf("CreateIssue %q: %s", subject, res.Error.Message)
		}
	}
	data, ok := loadPRFormData(workspace)().(prFormDataMsg)
	if !ok {
		t.Fatal("loadPRFormData gave no form data")
	}
	subjects := make([]string, 0, len(data.Issues))
	for _, issue := range data.Issues {
		subjects = append(subjects, issue.Subject)
	}
	if len(subjects) != 1 || subjects[0] != "Own issue" {
		t.Errorf("the closes choices are %v, want only the issue of the workspace", subjects)
	}
}

// TestPRForm_defaultBaseIsTheKnownDefault: the base field starts with the known default branch, and with no base when the repository has none, never with the checked-out branch.
func TestPRForm_defaultBaseIsTheKnownDefault(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	for _, c := range []struct{ rename, want string }{{"", "main"}, {"develop", ""}} {
		if c.rename != "" {
			if _, err := git.ExecGit(dir, []string{"branch", "-m", c.rename}); err != nil {
				t.Fatalf("rename the branch: %v", err)
			}
		}
		data, ok := loadPRFormData(dir)().(prFormDataMsg)
		if !ok {
			t.Fatal("loadPRFormData gave no form data")
		}
		if base := firstSliceVal(newPRForm(dir, data).data.Base); base != c.want {
			t.Errorf("the base field starts with %q, want %q", base, c.want)
		}
	}
}
