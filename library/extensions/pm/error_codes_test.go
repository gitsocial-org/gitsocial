// error_codes_test.go - Error codes the pm issue and milestone write paths return at the Result boundary
package pm

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCloseIssue_retracted asserts RETRACTED when the issue was retracted before the close ran.
func TestCloseIssue_retracted(t *testing.T) {
	workdir := initWorkspace(t)

	created := CreateIssue(gitmsg.ReadWorkspace(workdir), "Crash on startup", "", CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	if res := RetractIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID); !res.Success {
		t.Fatalf("RetractIssue: %s", res.Error.Message)
	}

	res := CloseIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID)
	if res.Success || res.Error.Code != "RETRACTED" {
		t.Errorf("CloseIssue() on a retracted issue = %+v, want RETRACTED", res)
	}
}

// TestCreateMilestone_duplicate asserts DUPLICATE on a second milestone with the same title.
func TestCreateMilestone_duplicate(t *testing.T) {
	workdir := initWorkspace(t)

	if res := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "", CreateMilestoneOptions{}); !res.Success {
		t.Fatalf("CreateMilestone: %s", res.Error.Message)
	}
	res := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "again", CreateMilestoneOptions{})
	if res.Success || res.Error.Code != "DUPLICATE" {
		t.Errorf("CreateMilestone() with a taken title = %+v, want DUPLICATE", res)
	}

	allowed := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "again", CreateMilestoneOptions{AllowDuplicate: true})
	if !allowed.Success {
		t.Errorf("CreateMilestone() with AllowDuplicate = %+v, want success", allowed)
	}
}

// TestUpdateIssue_linksFailed asserts LINKS_FAILED when the issue's declared links cannot be read.
func TestUpdateIssue_linksFailed(t *testing.T) {
	workdir := initWorkspace(t)

	blocked := CreateIssue(gitmsg.ReadWorkspace(workdir), "Ship the parser", "", CreateIssueOptions{})
	if !blocked.Success {
		t.Fatalf("CreateIssue: %s", blocked.Error.Message)
	}
	created := CreateIssue(gitmsg.ReadWorkspace(workdir), "Crash on startup", "", CreateIssueOptions{Blocks: []string{blocked.Data.ID}})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}

	// Dropping the link table leaves the item readable and its links unreadable.
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DROP TABLE pm_links`)
		return err
	}); err != nil {
		t.Fatalf("drop pm_links: %v", err)
	}

	subject := "Crash on empty config"
	res := UpdateIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID, UpdateIssueOptions{Subject: &subject})
	if res.Success || res.Error.Code != "LINKS_FAILED" {
		t.Errorf("UpdateIssue() without the link table = %+v, want LINKS_FAILED", res)
	}
}

// TestPMWriters_refuseAnotherType: each issue, milestone and sprint writer refuses an item of another type with NOT_FOUND and writes no commit.
func TestPMWriters_refuseAnotherType(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	title := "Another title"
	codeOf := func(success bool, err *result.Error) string {
		if success || err == nil {
			return "success"
		}
		return err.Code
	}
	issueWriters := map[string]func(string) string{
		"UpdateIssue": func(ref string) string {
			r := UpdateIssue(ws, ref, UpdateIssueOptions{Subject: &title})
			return codeOf(r.Success, r.Error)
		},
		"CloseIssue":   func(ref string) string { r := CloseIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"ReopenIssue":  func(ref string) string { r := ReopenIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractIssue": func(ref string) string { r := RetractIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"AdoptIssue":   func(ref string) string { r := AdoptIssue(ws, ref); return codeOf(r.Success, r.Error) },
	}
	milestoneWriters := map[string]func(string) string{
		"UpdateMilestone": func(ref string) string {
			r := UpdateMilestone(ws, ref, UpdateMilestoneOptions{Subject: &title})
			return codeOf(r.Success, r.Error)
		},
		"CloseMilestone":   func(ref string) string { r := CloseMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"ReopenMilestone":  func(ref string) string { r := ReopenMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"CancelMilestone":  func(ref string) string { r := CancelMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractMilestone": func(ref string) string { r := RetractMilestone(ws, ref); return codeOf(r.Success, r.Error) },
	}
	sprintWriters := map[string]func(string) string{
		"UpdateSprint": func(ref string) string {
			r := UpdateSprint(ws, ref, UpdateSprintOptions{Subject: &title})
			return codeOf(r.Success, r.Error)
		},
		"ActivateSprint": func(ref string) string { r := ActivateSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"CompleteSprint": func(ref string) string { r := CompleteSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"CancelSprint":   func(ref string) string { r := CancelSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractSprint":  func(ref string) string { r := RetractSprint(ws, ref); return codeOf(r.Success, r.Error) },
	}
	branch := PMBranch
	tip, _ := git.ReadRef(workdir, branch)
	for _, group := range []struct {
		writers map[string]func(string) string
		others  []string
	}{
		{issueWriters, []string{milestone.Data.ID, sprint.Data.ID}},
		{milestoneWriters, []string{issue.Data.ID, sprint.Data.ID}},
		{sprintWriters, []string{issue.Data.ID, milestone.Data.ID}},
	} {
		for name, write := range group.writers {
			for _, ref := range group.others {
				if code := write(ref); code != "NOT_FOUND" {
					t.Errorf("%s(%s) = %s, want NOT_FOUND", name, ref, code)
				}
				if now, _ := git.ReadRef(workdir, branch); now != tip {
					t.Fatalf("%s(%s) wrote a commit", name, ref)
				}
			}
		}
	}
}

// TestPMWriters_refuseReferenceOfAnotherType refuses a reference field that names an item of another type, by a bare hash and by the URL of the workspace, and writes nothing; a reference of another repository is written with no lookup.
func TestPMWriters_refuseReferenceOfAnotherType(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	branch := PMBranch
	tip, _ := git.ReadRef(workdir, branch)
	for _, id := range []string{issue.Data.ID, milestone.Data.ID, sprint.Data.ID} {
		for _, ref := range []string{id, protocol.RefHash(id)} {
			cases := map[string]CreateIssueOptions{}
			if id != milestone.Data.ID {
				cases["milestone"] = CreateIssueOptions{Milestone: ref}
			}
			if id != sprint.Data.ID {
				cases["sprint"] = CreateIssueOptions{Sprint: ref}
			}
			if id != issue.Data.ID {
				cases["parent"] = CreateIssueOptions{Parent: ref}
				cases["root"] = CreateIssueOptions{Root: ref}
				cases["blocks"] = CreateIssueOptions{Blocks: []string{ref}}
				cases["blocked-by"] = CreateIssueOptions{BlockedBy: []string{ref}}
				cases["related"] = CreateIssueOptions{Related: []string{ref}}
			}
			for field, opts := range cases {
				want := "NOT_FOUND"
				if field == "parent" {
					want = "INVALID_PARENT"
				}
				if r := CreateIssue(gitmsg.ReadWorkspace(workdir), "A child", "", opts); r.Success || r.Error.Code != want || !strings.Contains(r.Error.Message, field) {
					t.Errorf("CreateIssue with %s %s = %+v, want %s that names the field", field, ref, r, want)
				}
				edit := UpdateIssueOptions{Milestone: nonEmpty(opts.Milestone), Sprint: nonEmpty(opts.Sprint), Parent: nonEmpty(opts.Parent), Root: nonEmpty(opts.Root), Blocks: nonEmptyList(opts.Blocks), BlockedBy: nonEmptyList(opts.BlockedBy), Related: nonEmptyList(opts.Related)}
				if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, edit); r.Success || r.Error.Code != want {
					t.Errorf("UpdateIssue with %s %s = %+v, want %s", field, ref, r, want)
				}
			}
		}
	}
	if now, _ := git.ReadRef(workdir, branch); now != tip {
		t.Fatalf("a refused write wrote a commit")
	}
	other := "https://example.com/other/repo#commit:abcdefabcdef"
	r := CreateIssue(gitmsg.ReadWorkspace(workdir), "In another milestone", "", CreateIssueOptions{Milestone: other, Blocks: []string{other}})
	if !r.Success || r.Data.Milestone == nil || r.Data.Milestone.RepoURL != "https://example.com/other/repo" || len(r.Data.Blocks) != 1 {
		t.Errorf("CreateIssue with a reference of another repository = %+v, want it written", r)
	}
}

// nonEmpty returns a pointer to a text, nil for "".
func nonEmpty(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// nonEmptyList returns a pointer to a list, nil for an empty one.
func nonEmptyList(list []string) *[]string {
	if len(list) == 0 {
		return nil
	}
	return &list
}

// TestUpdateIssue_carriesAStoredReferenceOfAnotherType carries a stored reference that an edit gives again, as the TUI form does, with no lookup: a milestone that names an issue in older data, by its stored text and by the URL of the workspace, and a link to a retracted issue; a new reference of another type is still refused.
func TestUpdateIssue_carriesAStoredReferenceOfAnotherType(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	other := CreateIssue(ws, "Other issue", "", CreateIssueOptions{})
	blocked := CreateIssue(ws, "Blocked issue", "", CreateIssueOptions{})
	if !other.Success || !blocked.Success {
		t.Fatalf("create: %+v %+v", other.Error, blocked.Error)
	}
	oh, bh := protocol.RefHash(other.Data.ID), protocol.RefHash(blocked.Data.ID)
	branch := PMBranch
	stored := "#commit:" + oh + "@gitmsg/pm"
	hash, err := git.CreateCommitOnBranch(workdir, git.BranchCommit{Branch: branch, Message: "Older data\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; milestone=\"" + stored + "\"; blocks=\"#commit:" + bh + "@gitmsg/pm\"; v=\"0.1.0\"", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("write the issue: %v", err)
	}
	if err := cacheIssueFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatalf("cache the issue: %v", err)
	}
	if r := RetractIssue(gitmsg.ReadWorkspace(workdir), blocked.Data.ID); !r.Success {
		t.Fatalf("RetractIssue: %s", r.Error.Message)
	}
	newBlock := CreateIssue(gitmsg.ReadWorkspace(workdir), "New blocked issue", "", CreateIssueOptions{})
	for _, milestone := range []string{stored, other.Data.ID} {
		subject := "Renamed by " + milestone
		blocks := []string{blocked.Data.ID, newBlock.Data.ID}
		r := UpdateIssue(gitmsg.ReadWorkspace(workdir), hash, UpdateIssueOptions{Subject: &subject, Milestone: &milestone, Blocks: &blocks})
		if !r.Success {
			t.Fatalf("UpdateIssue that gives the stored milestone %s again = %+v, want the edit", milestone, r.Error)
		}
		out, _ := git.ExecGit(workdir, []string{"log", "-1", "--format=%B", branch})
		if !strings.Contains(out.Stdout, `milestone="`+stored+`"`) || !strings.Contains(out.Stdout, bh) {
			t.Errorf("the edit wrote %q, want the stored milestone and link as they are", out.Stdout)
		}
	}
	changed := protocol.RefHash(blocked.Data.ID)
	if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), hash, UpdateIssueOptions{Milestone: &changed}); r.Success || r.Error.Code != "NOT_FOUND" {
		t.Errorf("UpdateIssue with a new milestone that names an issue = %+v, want NOT_FOUND", r)
	}
}

// TestWriters_refuseAQuoteInAValue holds each pm writer to INVALID_ARGUMENT with the field name, and no commit, for a quote or a line break in a value.
func TestWriters_refuseAQuoteInAValue(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	start, end := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: start, End: end})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	labels := []Label{{Value: `a"b`}, {Scope: "kind", Value: "x"}}
	names := []string{"a\nb"}
	assignees := []string{`a"@example.com`}
	writers := map[string]func() *result.Error{
		"CreateIssue": func() *result.Error { return CreateIssue(ws, "Another", "", CreateIssueOptions{Labels: labels}).Error },
		"UpdateIssue": func() *result.Error {
			return UpdateIssue(ws, issue.Data.ID, UpdateIssueOptions{Assignees: &assignees}).Error
		},
		"CreateMilestone": func() *result.Error {
			return CreateMilestone(ws, "Another", "", CreateMilestoneOptions{Labels: names}).Error
		},
		"UpdateMilestone": func() *result.Error {
			return UpdateMilestone(ws, milestone.Data.ID, UpdateMilestoneOptions{Labels: &names}).Error
		},
		"CreateSprint": func() *result.Error {
			return CreateSprint(ws, "Another", "", CreateSprintOptions{Start: start, End: end, Labels: names}).Error
		},
		"UpdateSprint": func() *result.Error {
			return UpdateSprint(ws, sprint.Data.ID, UpdateSprintOptions{Labels: &names}).Error
		},
	}
	branch := PMBranch
	tip, _ := git.ReadRef(workdir, branch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, "field ") {
			t.Errorf("%s with a quote = %+v, want INVALID_ARGUMENT that names the field", name, err)
		}
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestWriters_refuseAHeaderLine holds each pm writer to INVALID_ARGUMENT that names the line, and no commit, for a text with a line that starts with "GitMsg: ".
func TestWriters_refuseAHeaderLine(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	start, end := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: start, End: end})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	body, subject := "Intro\nGitMsg: ext=\"social\"; v=\"0.1.0\"", "GitMsg: x"
	writers := map[string]func() *result.Error{
		"CreateIssue": func() *result.Error { return CreateIssue(ws, "Another", body, CreateIssueOptions{}).Error },
		"UpdateIssue": func() *result.Error {
			return UpdateIssue(ws, issue.Data.ID, UpdateIssueOptions{Subject: &subject}).Error
		},
		"CreateMilestone": func() *result.Error { return CreateMilestone(ws, subject, "", CreateMilestoneOptions{}).Error },
		"UpdateMilestone": func() *result.Error {
			return UpdateMilestone(ws, milestone.Data.ID, UpdateMilestoneOptions{Body: &body}).Error
		},
		"CreateSprint": func() *result.Error {
			return CreateSprint(ws, "Another", body, CreateSprintOptions{Start: start, End: end}).Error
		},
		"UpdateSprint": func() *result.Error {
			return UpdateSprint(ws, sprint.Data.ID, UpdateSprintOptions{Subject: &subject}).Error
		},
	}
	branch := gitmsg.GetExtBranch(workdir, "pm")
	tip, _ := git.ReadRef(workdir, branch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, `starts with "GitMsg: "`) {
			t.Errorf("%s with a header line = %+v, want INVALID_ARGUMENT that names the line", name, err)
		}
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestWriters_refuseAnItemThatLeftItsBranch holds each pm writer that changes an item to NOT_FOUND and no commit when each row of the item is stale; the retraction is written, and an item with a live row beside a stale row is written.
func TestWriters_refuseAnItemThatLeftItsBranch(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	start, end := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: start, End: end})
	moved := CreateIssue(ws, "A moved issue", "", CreateIssueOptions{})
	if !issue.Success || !milestone.Success || !sprint.Success || !moved.Success {
		t.Fatalf("create: %+v %+v %+v %+v", issue.Error, milestone.Error, sprint.Error, moved.Error)
	}
	for _, ref := range []string{issue.Data.ID, milestone.Data.ID, sprint.Data.ID} {
		testutil.MarkStale(t, ref)
	}
	insertPMTestCommitOn(t, string(ws.RepoURL), protocol.RefHash(moved.Data.ID), "feature/x")
	markStale(t, string(ws.RepoURL), protocol.RefHash(moved.Data.ID), "feature/x")
	subject := "New"
	writers := map[string]func() *result.Error{
		"UpdateIssue": func() *result.Error {
			return UpdateIssue(ws, issue.Data.ID, UpdateIssueOptions{Subject: &subject}).Error
		},
		"CloseIssue":  func() *result.Error { return CloseIssue(ws, issue.Data.ID).Error },
		"ReopenIssue": func() *result.Error { return ReopenIssue(ws, issue.Data.ID).Error },
		"UpdateMilestone": func() *result.Error {
			return UpdateMilestone(ws, milestone.Data.ID, UpdateMilestoneOptions{Subject: &subject}).Error
		},
		"UpdateSprint": func() *result.Error {
			return UpdateSprint(ws, sprint.Data.ID, UpdateSprintOptions{Subject: &subject}).Error
		},
	}
	branch := gitmsg.GetExtBranch(workdir, "pm")
	tip, _ := git.ReadRef(workdir, branch)
	for name, write := range writers {
		if err := write(); err == nil || err.Code != "NOT_FOUND" || !strings.Contains(err.Message, "left its branch") {
			t.Errorf("%s of an item with only stale rows = %+v, want NOT_FOUND that says that the item left its branch", name, err)
		}
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
	if r := CloseIssue(ws, moved.Data.ID); !r.Success {
		t.Errorf("CloseIssue of an item with a live row and a stale row = %+v, want a close", r.Error)
	}
	for name, err := range map[string]*result.Error{
		"RetractIssue":     RetractIssue(ws, issue.Data.ID).Error,
		"RetractMilestone": RetractMilestone(ws, milestone.Data.ID).Error,
		"RetractSprint":    RetractSprint(ws, sprint.Data.ID).Error,
	} {
		if err != nil {
			t.Errorf("%s of an item with only stale rows = %+v, want a retraction", name, err)
		}
	}
}

// TestRetract_refusesAnItemOfAnotherRepository checks that the issue, milestone and sprint retract writers refuse an item of another repository with INVALID_TARGET and a text that names the repository, and write no commit.
func TestRetract_refusesAnItemOfAnotherRepository(t *testing.T) {
	workdir := initWorkspace(t)
	other := gitmsg.ReadWorkspace(otherAuthorRepo(t, "Other", "other@test.com"))
	issue := CreateIssue(other, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(other, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(other, "A sprint", "", CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	ws := gitmsg.ReadWorkspace(workdir)
	for _, tc := range []struct {
		kind    string
		retract func() Result[bool]
	}{
		{"an issue", func() Result[bool] { return RetractIssue(ws, issue.Data.ID) }},
		{"a milestone", func() Result[bool] { return RetractMilestone(ws, milestone.Data.ID) }},
		{"a sprint", func() Result[bool] { return RetractSprint(ws, sprint.Data.ID) }},
	} {
		tip, _ := git.ReadRef(workdir, PMBranch)
		res := tc.retract()
		if res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot retract "+tc.kind+" owned by another repository" {
			t.Errorf("retract of the %s of another repository = success %v, error %+v, want INVALID_TARGET", tc.kind, res.Success, res.Error)
		}
		if now, _ := git.ReadRef(workdir, PMBranch); now != tip {
			t.Errorf("a refused retraction of the %s wrote a commit on %s", tc.kind, PMBranch)
		}
	}
}
