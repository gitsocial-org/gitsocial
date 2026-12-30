// view_post_history_test.go - The number and the label of each row of the post history and of its diff
package tuisocial

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPostHistory_labelsOfTheLoaders checks the rows, the headings and the diff labels of a post with three versions and a proposal between the second and the third.
func TestPostHistory_labelsOfTheLoaders(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const owner, fork = "https://example.invalid/owner/repo", "https://example.invalid/fork/repo"
	edits := `edits="#commit:aaaaaaaaaaaa@gitmsg/social"; `
	header := func(edit string) string { return `GitMsg: ext="social"; type="post"; ` + edit + `v="0.1.0"` }
	rows := []cache.Commit{
		{Hash: "aaaaaaaaaaaa", RepoURL: owner, Message: "V1\n\n" + header("")},
		{Hash: "bbbbbbbbbbbb", RepoURL: owner, Message: "V2\n\n" + header(edits)},
		{Hash: "cccccccccccc", RepoURL: fork, Message: "P1\n\n" + header(`edits="`+owner+`#commit:aaaaaaaaaaaa@gitmsg/social"; `)},
		{Hash: "dddddddddddd", RepoURL: owner, Message: "V3\n\n" + header(edits)},
	}
	for i := range rows {
		rows[i].Branch, rows[i].Timestamp = "gitmsg/social", time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions() error = %v", err)
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, "aaaaaaaaaaaa", owner, "gitmsg/social")
	items, err := loadPostHistory(tuicore.HistoryLoadContext{Workspace: gitmsg.Workspace{RepoURL: owner}, Ref: ref})
	if err != nil {
		t.Fatalf("loadPostHistory() error = %v", err)
	}
	p := tuicore.NewVersionPicker()
	p.SetSize(120, 40)
	p.SetItems(items)
	list := strings.Join(regexp.MustCompile(`(Version \d+ \(\w+\)|Proposal) - [0-9a-f]{12}`).FindAllString(p.Render(), -1), ", ")
	if want := "Version 3 (current) - dddddddddddd, Proposal - cccccccccccc, Version 2 (v2) - bbbbbbbbbbbb, Version 1 (original) - aaaaaaaaaaaa"; list != want {
		t.Errorf("the rows of the post history = %q, want %q", list, want)
	}
	heading := regexp.MustCompile(`Version \d+ of \d+ \(\w+\)|Proposal`)
	p.HandleKey("enter")
	headings := make([]string, 0, len(items))
	for range items {
		headings = append(headings, heading.FindString(strings.SplitN(p.Render(), "\n", 2)[0]))
		p.HandleKey("right")
	}
	if got, want := strings.Join(headings, ", "), "Version 3 of 3 (current), Proposal, Version 2 of 3 (v2), Version 1 of 3 (original)"; got != want {
		t.Errorf("the headings of the post history = %q, want %q", got, want)
	}
	versions, err := loadPostHistoryVersions(t.TempDir(), map[string]string{"postID": ref})
	if err != nil {
		t.Fatalf("loadPostHistoryVersions() error = %v", err)
	}
	labels := make([]string, 0, len(versions))
	for _, v := range versions {
		labels = append(labels, v.Label)
	}
	if got, want := strings.Join(labels, " "), "original v2 proposal current"; got != want {
		t.Errorf("the labels of the post diff from the oldest row = %q, want %q", got, want)
	}
}

// TestPostHistory_badgeShowsTheEmail: a verified row of the history shows the email after the name, also with the email setting off, and one time with it on; a row with no mark follows the setting.
func TestPostHistory_badgeShowsTheEmail(t *testing.T) {
	post := social.Post{ItemHead: resolve.ItemHead{ID: "https://example.test/team/up#commit:c0de00000006", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}, Timestamp: time.Unix(0, 0).UTC()}}
	post.Display.IsVerified = true
	for _, showEmail := range []bool{false, true} {
		got := ansiCodes.ReplaceAllString((postVersionItem{Post: post, ShowEmail: showEmail}).RenderListEntry(1, "current", false, 120), "")
		if strings.Count(got, "ann@example.test") != 1 || !strings.Contains(got, "Ann <ann@example.test> ⚿") {
			t.Errorf("verified row with show_email %v = %q, want the name with the email one time and the mark", showEmail, got)
		}
	}
	post.Display.IsVerified = false
	if got := (postVersionItem{Post: post}).RenderListEntry(1, "current", false, 120); strings.Contains(got, "ann@example.test") {
		t.Errorf("row with no mark and show_email off = %q, want no email", got)
	}
}
