// firstversion_test.go - Tests of the first versions that the import writes with the builders of the extensions
package importpkg

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestImport_leavesOutWhatTheWriterRefuses: a forge post or comment of only spaces and a pull request with no base or head branch are left out with an import error, as their Create writer refuses them, and the other items are written.
func TestImport_leavesOutWhatTheWriterRefuses(t *testing.T) {
	opts := newRunOptions(t)
	a := newFakeAdapter()
	a.pmPlan.Comments = append(a.pmPlan.Comments, ImportComment{ExternalID: "101", PostID: "1", Content: " \n ", CreatedAt: fakeCreatedAt})
	pr := a.revPlan.PRs[0]
	noBase, noHead := pr, pr
	noBase.ExternalID, noBase.Number, noBase.BaseBranch = "8", 8, ""
	noHead.ExternalID, noHead.Number, noHead.HeadBranch = "9", 9, ""
	a.revPlan.PRs = append(a.revPlan.PRs, noBase, noHead)
	a.revPlan.Comments = []ImportComment{{ExternalID: "200", PostID: "7", Content: "\t", CreatedAt: fakeCreatedAt}}
	a.socPlan.Posts = append(a.socPlan.Posts, ImportPost{ExternalID: "10", Content: "  ", CreatedAt: fakeCreatedAt})
	a.socPlan.Comments = append(a.socPlan.Comments, ImportComment{ExternalID: "901", PostID: "9", Content: "\n", CreatedAt: fakeCreatedAt})
	stats, _, err := Run(a, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	left := map[string]string{}
	for _, e := range stats.Errors {
		left[e.Type+" "+e.ExternalID] = e.Message
	}
	want := map[string]string{
		"issue-comment 101": "comment content is empty", "pr 8": "field base is empty", "pr 9": "field head is empty",
		"pr-comment 200": "comment content is empty", "post 10": "post content is empty", "comment 901": "comment content is empty",
	}
	for item, text := range want {
		if !strings.Contains(left[item], text) {
			t.Errorf("the import error of %s = %q, want %q", item, left[item], text)
		}
	}
	if len(left) != len(want) || stats.Issues != 2 || stats.PRs != 1 || stats.Posts != 1 || stats.Comments != 2 {
		t.Errorf("stats = %+v, want the six items left out and each other item written", stats)
	}
}

// TestImport_skipsAnItemThatAnOlderBuildWrote: an import over first versions that an older build wrote, a post of only spaces and a pull request with base="#branch:", with no mapping, maps them from their commits and writes no commit and no error; an --update after a forge change writes one edit of each, as main does.
func TestImport_skipsAnItemThatAnOlderBuildWrote(t *testing.T) {
	opts := newRunOptions(t)
	older := map[string]string{
		"gitmsg/social": "\n\nGitMsg: ext=\"social\"; type=\"post\"; origin-platform=\"github\"; origin-time=\"2024-06-15T12:00:00Z\"; origin-url=\"https://github.com/acme/widgets/discussions/10\"; v=\"0.1.0\"",
		"gitmsg/review": "No base\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; origin-platform=\"github\"; origin-time=\"2024-06-15T12:00:00Z\"; origin-url=\"https://github.com/acme/widgets/pull/8\"; state=\"open\"; base=\"#branch:\"; base-tip=\"111111111111\"; head=\"#branch:g\"; head-tip=\"333333333333\"; v=\"0.1.0\"",
	}
	for branch, message := range older {
		if _, err := git.FastImportCommits(opts.Workspace.Dir, branch, []string{message}, []time.Time{fakeCreatedAt}); err != nil {
			t.Fatal(err)
		}
	}
	a := emptyPlans()
	a.revPlan.PRs = []ImportPR{{ExternalID: "8", Number: 8, Title: "No base", State: "open", HeadBranch: "g", BaseSHA: "1111111111111111", HeadSHA: "3333333333333333", CreatedAt: fakeCreatedAt}}
	a.socPlan.Posts = []ImportPost{{ExternalID: "10", Content: " \n ", CreatedAt: fakeCreatedAt}}
	for _, update := range []bool{false, true} {
		run := opts
		run.Update = update
		stats, _, err := Run(a, run)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if stats.Total() != 0 || stats.Skipped != 2 || len(stats.Errors) != 0 {
			t.Errorf("update %v: stats = %+v, want the two items skipped", update, stats)
		}
		for branch := range older {
			if n := len(branchCommits(t, opts.Workspace.Dir, branch)); n != 1 {
				t.Errorf("update %v: %s has %d commits, want the one of the older build", update, branch, n)
			}
		}
	}
	a.revPlan.PRs[0].Title, a.socPlan.Posts[0].Content = "No base, renamed", "A text now"
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if stats.UpdatedPRs != 1 || stats.UpdatedPosts != 1 || len(stats.Errors) != 0 {
		t.Errorf("update after a forge change: stats = %+v, want one edit of each item", stats)
	}
	for branch, text := range map[string]string{"gitmsg/review": "No base, renamed", "gitmsg/social": "A text now"} {
		commits := branchCommits(t, opts.Workspace.Dir, branch)
		if msg := protocol.ParseMessage(commits[0].Message); len(commits) != 2 || msg == nil || msg.Header.Fields["edits"] == "" || !strings.HasPrefix(msg.Content, text) {
			t.Errorf("%s after the forge change: %d commits, tip %q, want an edit with %q", branch, len(commits), commits[0].Message, text)
		}
	}
}

// TestImport_skipsACommentThatAnOlderBuildWrote: an import over a post and a comment with the reference section of the import before social.RefSection, with no mapping, maps them from their commits and writes no commit.
func TestImport_skipsACommentThatAnOlderBuildWrote(t *testing.T) {
	opts := newRunOptions(t)
	post := "Hello\n\nGitMsg: ext=\"social\"; type=\"post\"; origin-author-email=\"a@example.com\"; origin-author-name=\"A\"; origin-platform=\"github\"; origin-time=\"2024-06-15T12:00:00Z\"; origin-url=\"https://github.com/acme/widgets/discussions/10\"; v=\"0.1.0\""
	hashes, err := git.FastImportCommits(opts.Workspace.Dir, "gitmsg/social", []string{post}, []time.Time{fakeCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	ref := "#commit:" + hashes[0] + "@gitmsg/social"
	comment := "Nice\n\nGitMsg: ext=\"social\"; type=\"comment\"; origin-author-email=\"b@example.com\"; origin-author-name=\"B\"; origin-platform=\"github\"; origin-time=\"2024-06-15T12:00:00Z\"; origin-url=\"https://github.com/acme/widgets/discussions/10#discussioncomment-900\"; original=\"" + ref + "\"; v=\"0.1.0\"\nGitMsg-Ref: ext=\"social\"; type=\"post\"; author=\"A\"; email=\"a@example.com\"; time=\"2024-06-15T12:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Hello"
	if _, err := git.FastImportCommits(opts.Workspace.Dir, "gitmsg/social", []string{comment}, []time.Time{fakeCreatedAt}); err != nil {
		t.Fatal(err)
	}
	a := emptyPlans()
	a.socPlan.Posts = []ImportPost{{ExternalID: "10", Content: "Hello", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt}}
	a.socPlan.Comments = []ImportComment{{ExternalID: "900", PostID: "10", Content: "Nice", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt}}
	for _, update := range []bool{false, true} {
		run := opts
		run.Update = update
		stats, _, err := Run(a, run)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if stats.Total() != 0 || len(stats.Errors) != 0 {
			t.Errorf("update %v: stats = %+v, want no commit", update, stats)
		}
		if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/social")); n != 2 {
			t.Errorf("update %v: the social branch has %d commits, want the two of the older build", update, n)
		}
	}
}
