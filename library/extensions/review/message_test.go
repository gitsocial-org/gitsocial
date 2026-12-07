// message_test.go - Tests of the message of a new pull request
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCreatePR_writesTheMessageOfPullRequestMessage: CreatePR writes the message that PullRequestMessage gives for the same options, each field of the options has its value in the stored header, the origin fields included, and both refuse a pull request with no base or no head with one text.
func TestCreatePR_writesTheMessageOfPullRequestMessage(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	origin := &protocol.Origin{AuthorName: "Bob", AuthorEmail: "bob@example.com", Platform: "github", Time: "2024-06-15T12:00:00Z", URL: "https://github.com/acme/widgets/pull/7"}
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{})
	first := CreatePR(gitmsg.ReadWorkspace(dir), "First", "", CreatePROptions{Base: "main", Head: "first", AllowUnpublishedHead: true})
	if !issue.Success || !first.Success {
		t.Fatalf("fixture: %+v %+v", issue.Error, first.Error)
	}
	closes := "#commit:" + protocol.RefHash(issue.Data.ID)[:12] + "@" + pm.PMBranch
	dependsOn := "#commit:" + protocol.RefHash(first.Data.ID)[:12] + "@" + ReviewBranch
	for _, tc := range []struct {
		opts CreatePROptions
		want map[string]string
	}{
		{CreatePROptions{Base: "#branch:main", Head: "#branch:feature", BaseTip: "111111111111", HeadTip: "222222222222"},
			map[string]string{"state": "open", "base": "#branch:main", "head": "#branch:feature", "base-tip": "111111111111", "head-tip": "222222222222"}},
		{CreatePROptions{Base: "#branch:main", Head: "https://github.com/forker/widgets#branch:patch-1", BaseTip: "111111111111", HeadTip: "333333333333", Draft: true,
			Reviewers: []string{"dan@example.com", "Carol@Example.com"}, Labels: []string{"kind/feature", "area/Net"}, Closes: []string{closes}, DependsOn: []string{dependsOn}, Origin: origin},
			map[string]string{"state": "open", "draft": "true", "base": "#branch:main", "head": "https://github.com/forker/widgets#branch:patch-1", "base-tip": "111111111111", "head-tip": "333333333333",
				"reviewers": "dan@example.com,Carol@Example.com", "labels": "kind/feature,area/Net", "closes": closes, "depends-on": dependsOn,
				"origin-author-name": "Bob", "origin-author-email": "bob@example.com", "origin-platform": "github", "origin-time": "2024-06-15T12:00:00Z", "origin-url": origin.URL}},
	} {
		if res := CreatePR(gitmsg.ReadWorkspace(dir), "Ädd ✓", "Body\n\nCloses: #1", tc.opts); !res.Success {
			t.Fatalf("CreatePR: %+v", res.Error)
		}
		built, err := PullRequestMessage("Ädd ✓", "Body\n\nCloses: #1", tc.opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, dir, ReviewBranch, built, err)).Header.Fields, tc.want)
	}
	for _, opts := range []CreatePROptions{{Head: "#branch:feature"}, {Base: "#branch:main"}} {
		res := CreatePR(gitmsg.ReadWorkspace(dir), "No end", "", opts)
		_, err := PullRequestMessage("No end", "", opts)
		if res.Success || err == nil || res.Error.Code != "INVALID_ARGUMENT" || res.Error.Message != err.Error() {
			t.Errorf("pull request %+v: CreatePR %+v and PullRequestMessage %v, want one refusal", opts, res.Error, err)
		}
	}
}
