// edit_nav_target_test.go - Tests of the location that an edit of each type of item opens
package tui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestEditNavTarget_eachItemType checks the location of an edit of a post, a comment, an issue, a milestone, a sprint, a pull request, a feedback, a release and a memo, of a canonical with a header and no row in an item table, and of a release and an issue with no type in the header.
func TestEditNavTarget_eachItemType(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	NewModel(workdir, t.TempDir())
	const repo = "https://github.com/test/edits"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	prRef := protocol.CreateRef(protocol.RefTypeCommit, "aa0000000001", repo, "gitmsg/review")
	cases := []struct {
		name, ext, fields string
		insert            func(key protocol.CommitKey, branch string) error
		want              func(canonical string) tuicore.Location
	}{
		{"post", "social", `type="post"`, func(k protocol.CommitKey, b string) error {
			return social.InsertSocialItem(social.SocialItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "post"})
		}, tuicore.LocDetail},
		{"comment", "social", `type="comment"`, func(k protocol.CommitKey, b string) error {
			return social.InsertSocialItem(social.SocialItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "comment"})
		}, tuicore.LocDetail},
		{"issue", "pm", `type="issue"; state="open"`, func(k protocol.CommitKey, b string) error {
			return pm.InsertPMItem(pm.PMItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "issue", State: "open"})
		}, tuicore.LocPMIssueDetail},
		{"milestone", "pm", `type="milestone"; state="open"`, func(k protocol.CommitKey, b string) error {
			return pm.InsertPMItem(pm.PMItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "milestone", State: "open"})
		}, tuicore.LocPMMilestoneDetail},
		{"sprint", "pm", `type="sprint"; state="planned"`, func(k protocol.CommitKey, b string) error {
			return pm.InsertPMItem(pm.PMItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "sprint", State: "planned"})
		}, tuicore.LocPMSprintDetail},
		{"pull request", "review", `type="pull-request"; state="open"`, func(k protocol.CommitKey, b string) error {
			return review.InsertReviewItem(review.ReviewItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "pull-request", State: "open"})
		}, tuicore.LocReviewPRDetail},
		{"feedback", "review", `type="feedback"`, func(k protocol.CommitKey, b string) error {
			return review.InsertReviewItem(review.ReviewItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: repo, Hash: "aa0000000001", Branch: "gitmsg/review"}})
		}, func(canonical string) tuicore.Location {
			loc := tuicore.LocReviewPRDetail(prRef)
			loc.Params["focusID"] = canonical
			return loc
		}},
		{"release", "release", `type="release"; tag="v1.0.0"`, func(k protocol.CommitKey, b string) error {
			return release.InsertReleaseItem(release.ReleaseItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Tag: "v1.0.0"})
		}, tuicore.LocReleaseDetail},
		{"memo", "memo", `type="memo"`, func(k protocol.CommitKey, b string) error {
			return memo.InsertMemoItem(memo.MemoItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "memo"})
		}, tuicore.LocMemoDetail},
		{"canonical with a header and no item row", "pm", `type="issue"; state="open"`, nil, tuicore.LocPMIssueDetail},
		{"release with no type", "release", `tag="v2.0.0"`, func(k protocol.CommitKey, b string) error {
			return release.InsertReleaseItem(release.ReleaseItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Tag: "v2.0.0"})
		}, tuicore.LocDetail},
		{"issue with no type", "pm", `state="open"`, func(k protocol.CommitKey, b string) error {
			return pm.InsertPMItem(pm.PMItem{RepoURL: k.RepoURL, Hash: k.Hash, Branch: b, Type: "issue", State: "open"})
		}, tuicore.LocDetail},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			branch := "gitmsg/" + tc.ext
			canonical := protocol.CommitKey{RepoURL: repo, Hash: fmt.Sprintf("c%011x", i+1)}
			edit := protocol.CommitKey{RepoURL: repo, Hash: fmt.Sprintf("e%011x", i+1)}
			canonicalRef := protocol.CreateRef(protocol.RefTypeCommit, canonical.Hash, repo, branch)
			if err := cache.InsertCommits([]cache.Commit{
				{Hash: canonical.Hash, RepoURL: repo, Branch: branch, AuthorName: "A", AuthorEmail: "a@example.com", Message: "Item\n\nGitMsg: ext=\"" + tc.ext + "\"; " + tc.fields + "; v=\"0.1.0\"", Timestamp: at},
				{Hash: edit.Hash, RepoURL: repo, Branch: branch, AuthorName: "A", AuthorEmail: "a@example.com", Message: "Item edited\n\nGitMsg: ext=\"" + tc.ext + "\"; " + tc.fields + "; edits=\"" + canonicalRef + "\"; v=\"0.1.0\"", Timestamp: at.Add(time.Minute)},
			}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if tc.insert != nil {
				if err := tc.insert(canonical, branch); err != nil {
					t.Fatalf("insert the item: %v", err)
				}
			}
			got := editNavTarget(protocol.CreateRef(protocol.RefTypeCommit, edit.Hash, repo, branch))
			if want := tc.want(canonicalRef); !reflect.DeepEqual(got, want) {
				t.Errorf("editNavTarget() = %+v, want %+v", got, want)
			}
		})
	}
}
