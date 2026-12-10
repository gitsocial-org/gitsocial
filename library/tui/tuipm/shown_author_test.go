// shown_author_test.go - Tests that the issue card, the issue detail and the board show the author and the time of the library item
package tuipm

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// shownAuthorIssues stores the items of testutil.ShownAuthorCommits as issues and returns them as the library reads them.
func shownAuthorIssues(t *testing.T) []pm.Issue {
	t.Helper()
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: repo, Branch: "gitmsg/pm"}, "pm", "issue")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	issues := make([]pm.Issue, 0, len(commits))
	for _, c := range commits {
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
		res := pm.GetIssue(gitmsg.Workspace{RepoURL: repo}, string(c.RepoURL)+"#commit:"+c.Hash+"@"+c.Branch)
		if !res.Success {
			t.Fatalf("GetIssue(%s) = %s", c.Hash, res.Error.Message)
		}
		issues = append(issues, res.Data)
	}
	return issues
}

// TestCard_showsTheItemAuthor: the card of an imported or adopted issue names the author and the time of the item, and no origin text of its own.
func TestCard_showsTheItemAuthor(t *testing.T) {
	for _, issue := range shownAuthorIssues(t) {
		var parts []string
		for _, p := range issueToCardWithOptions(issue, issueToCardOptions{}).Header.Subtitle {
			parts = append(parts, p.Text)
		}
		subtitle := strings.Join(parts, " | ")
		if strings.Contains(subtitle, "not-a-date") {
			t.Errorf("%s: subtitle %q shows the origin time text", issue.Subject, subtitle)
		}
		if issue.Origin != nil && (!strings.Contains(subtitle, issue.Author.Name) || !strings.Contains(subtitle, tuicore.FormatTime(issue.Timestamp))) {
			t.Errorf("%s: subtitle %q, want %q and %q", issue.Subject, subtitle, issue.Author.Name, tuicore.FormatTime(issue.Timestamp))
		}
		if issue.Adopts != "" && !strings.Contains(subtitle, "· "+issue.Author.Name) {
			t.Errorf("%s: subtitle %q, want the adopted part with %q", issue.Subject, subtitle, issue.Author.Name)
		}
	}
}

// TestDetail_showsTheItemAuthor: the title of the detail of an imported or adopted issue names the author and the time of the item.
func TestDetail_showsTheItemAuthor(t *testing.T) {
	for _, issue := range shownAuthorIssues(t) {
		title := (&issueDetailView{issue: &issue}).Title()
		if want := " · " + issue.Author.Name + " · " + tuicore.FormatTime(issue.Timestamp) + " · "; !strings.Contains(title, want) {
			t.Errorf("title %q, want %q", title, want)
		}
	}
}

// TestBoardView_laneOfAnAdoptedIssue: the author lane of an adopted issue is the author of its original.
func TestBoardView_laneOfAnAdoptedIssue(t *testing.T) {
	for _, issue := range shownAuthorIssues(t) {
		if issue.Adopts == "" {
			continue
		}
		v := &boardView{}
		v.prefs.SwimlaneField = "author"
		if got := v.getSwimlaneValue(issue); got != "Ann" {
			t.Errorf("lane = %q, want Ann", got)
		}
	}
}

// shownAuthorText is the name of an author with the email, as a card with the email setting on shows it.
func shownAuthorText(a resolve.Author) string {
	return a.Name + " <" + a.Email + ">"
}

// shownAuthorPMItems stores the items of testutil.ShownAuthorCommits as milestones and sprints and returns them as the library reads them.
func shownAuthorPMItems(t *testing.T) ([]pm.Milestone, []pm.Sprint) {
	t.Helper()
	testutil.OpenTempCache(t, "")
	var milestones []pm.Milestone
	var sprints []pm.Sprint
	for _, itemType := range []string{"milestone", "sprint"} {
		repo := protocol.RepoID("https://example.test/team/" + itemType)
		ws := gitmsg.Workspace{RepoURL: repo}
		commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: repo, Branch: "gitmsg/pm"}, "pm", itemType)
		if err := cache.InsertCommits(commits); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, c := range commits {
			if err := pm.InsertPMItem(pm.PMItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: itemType, State: "open"}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
			ref := string(c.RepoURL) + "#commit:" + c.Hash + "@" + c.Branch
			if itemType == "milestone" {
				res := pm.GetMilestone(ws, ref)
				if !res.Success {
					t.Fatalf("GetMilestone(%s) = %s", c.Hash, res.Error.Message)
				}
				milestones = append(milestones, res.Data)
			} else {
				res := pm.GetSprint(ws, ref)
				if !res.Success {
					t.Fatalf("GetSprint(%s) = %s", c.Hash, res.Error.Message)
				}
				sprints = append(sprints, res.Data)
			}
		}
	}
	return milestones, sprints
}

// TestPMCards_showTheItemAuthor: the card and the detail title of an imported or adopted milestone and sprint name the author with the email and the time of the item, and no origin text of their own.
func TestPMCards_showTheItemAuthor(t *testing.T) {
	milestones, sprints := shownAuthorPMItems(t)
	check := func(kind string, card tuicore.Card, title string, author resolve.Author, at time.Time) {
		t.Helper()
		parts := make([]string, 0, len(card.Header.Subtitle))
		for _, p := range card.Header.Subtitle {
			parts = append(parts, p.Text)
		}
		subtitle := strings.Join(parts, " | ")
		if card.Header.Title != shownAuthorText(author) || !strings.Contains(subtitle, tuicore.FormatTime(at)) || strings.Contains(subtitle, "not-a-date") {
			t.Errorf("%s card: title %q, subtitle %q, want %q and %q", kind, card.Header.Title, subtitle, shownAuthorText(author), tuicore.FormatTime(at))
		}
		if want := " · " + shownAuthorText(author) + " · " + tuicore.FormatTime(at) + " · "; !strings.Contains(title, want) {
			t.Errorf("%s detail: title %q, want %q", kind, title, want)
		}
	}
	for _, m := range milestones {
		check("milestone", milestoneToCardWithOptions(m, milestoneToCardOptions{ShowEmail: true}), (&milestoneDetailView{milestone: &m, showEmail: true}).Title(), m.Author, m.Timestamp)
	}
	for _, s := range sprints {
		check("sprint", sprintToCardWithOptions(s, sprintToCardOptions{ShowEmail: true}), (&sprintDetailView{sprint: &s, showEmail: true}).Title(), s.Author, s.Timestamp)
	}
	if len(milestones) != 3 || len(sprints) != 3 {
		t.Fatalf("milestones %d, sprints %d, want 3 of each", len(milestones), len(sprints))
	}
}
