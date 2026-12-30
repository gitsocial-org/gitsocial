// util_register_test.go - Tests for review card conversion and helpers
package tuireview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestBranchFormValue: the edit form starts with the name of a relative branch, and with each other reference as it is.
func TestBranchFormValue(t *testing.T) {
	tests := []struct {
		name string
		ref  string
		want string
	}{
		{"local branch", "#branch:main", "main"},
		{"local feature", "#branch:feature/auth", "feature/auth"},
		{"remote branch", "https://github.com/user/repo#branch:main", "https://github.com/user/repo#branch:main"},
		{"empty", "", ""},
		{"not a branch ref", "#commit:abc123456789", "#commit:abc123456789"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := branchFormValue(tt.ref)
			if got != tt.want {
				t.Errorf("branchFormValue(%q) = %q, want %q", tt.ref, got, tt.want)
			}
		})
	}
}

func TestBranchRefLocation(t *testing.T) {
	loc := branchRefLocation("#branch:main", "https://github.com/user/repo")
	if loc == nil {
		t.Fatal("branchRefLocation() returned nil for valid local branch")
	}
	if loc.Params["url"] != "https://github.com/user/repo" {
		t.Errorf("url = %q", loc.Params["url"])
	}

	loc = branchRefLocation("#branch:dev", "")
	if loc != nil {
		t.Error("branchRefLocation() should return nil when no workspace URL and local ref")
	}

	loc = branchRefLocation("", "https://github.com/user/repo")
	if loc != nil {
		t.Error("branchRefLocation() should return nil for empty ref")
	}

	loc = branchRefLocation("#commit:abc123456789", "https://github.com/user/repo")
	if loc != nil {
		t.Error("branchRefLocation() should return nil for non-branch ref")
	}
}

func TestPrDimmedChecker(t *testing.T) {
	open := review.PullRequest{State: review.PRStateOpen}
	if prDimmedChecker(open) {
		t.Error("open PR should not be dimmed")
	}

	closed := review.PullRequest{State: review.PRStateClosed}
	if !prDimmedChecker(closed) {
		t.Error("closed PR should be dimmed")
	}

	retracted := review.PullRequest{ItemHead: resolve.ItemHead{IsRetracted: true}}
	if !prDimmedChecker(retracted) {
		t.Error("retracted PR should be dimmed")
	}

	wrapped := prItemData{PR: review.PullRequest{State: review.PRStateClosed}}
	if !prDimmedChecker(wrapped) {
		t.Error("wrapped closed PR should be dimmed")
	}

	if prDimmedChecker("invalid") {
		t.Error("invalid type should not be dimmed")
	}
}

func TestPRToCard_basic(t *testing.T) {
	pr := review.PullRequest{
		ItemHead: resolve.ItemHead{
			Subject:   "Add auth",
			Body:      "Implements OAuth",
			Author:    resolve.Author{Name: "Alice", Email: "alice@test.com"},
			Timestamp: time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC),
		},
		State: review.PRStateOpen,
	}
	card := prToCardWithOptions(pr, prToCardOptions{})
	if card.Header.Icon != "△" {
		t.Errorf("Icon = %q, want △", card.Header.Icon)
	}
	if card.Header.Title != "Add auth" {
		t.Errorf("Title = %q, want 'Add auth'", card.Header.Title)
	}
	if card.Content.Text != "Implements OAuth" {
		t.Errorf("Content.Text = %q", card.Content.Text)
	}
}

func TestPRToCard_withBranches(t *testing.T) {
	pr := review.PullRequest{
		ItemHead: resolve.ItemHead{
			Subject: "Feature",
			Author:  resolve.Author{Name: "Dev"},
		},
		State: review.PRStateOpen,
		Base:  "#branch:main",
		Head:  "#branch:feature/auth",
	}
	card := prToCardWithOptions(pr, prToCardOptions{})
	foundBase := false
	foundHead := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "main ←" {
			foundBase = true
		}
		if p.Text == "feature/auth" {
			foundHead = true
		}
	}
	if !foundBase {
		t.Error("should include base branch in subtitle")
	}
	if !foundHead {
		t.Error("should include head branch in subtitle")
	}
}

func TestPRToCard_withReviewSummary(t *testing.T) {
	pr := review.PullRequest{
		ItemHead: resolve.ItemHead{
			Subject: "PR",
			Author:  resolve.Author{Name: "Dev"},
		},
		State: review.PRStateOpen,
		ReviewSummary: review.ReviewSummary{
			Approved:         2,
			ChangesRequested: 1,
		},
	}
	card := prToCardWithOptions(pr, prToCardOptions{})
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "[✓2 ✗1]" {
			found = true
		}
	}
	if !found {
		t.Error("should include review summary [✓2 ✗1] in subtitle")
	}
}

func TestPRToCardWithOptions_showEmail(t *testing.T) {
	pr := review.PullRequest{
		ItemHead: resolve.ItemHead{
			Subject: "PR",
			Author:  resolve.Author{Name: "Bob", Email: "bob@test.com"},
		},
		State: review.PRStateOpen,
	}
	card := prToCardWithOptions(pr, prToCardOptions{ShowEmail: true})
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "Bob <bob@test.com>" {
			found = true
		}
	}
	if !found {
		t.Error("ShowEmail=true should include email in subtitle")
	}
}

func TestFeedbackToCard_approved(t *testing.T) {
	fb := review.Feedback{
		ItemHead: resolve.ItemHead{
			Author:    resolve.Author{Name: "Reviewer", Email: "rev@test.com"},
			Timestamp: time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC),
		},
		Content:     "LGTM",
		ReviewState: review.ReviewStateApproved,
	}
	card := feedbackToCard(fb, "", true, false, nil)
	if card.Header.Icon != "✓" {
		t.Errorf("Icon = %q, want ✓ for approved", card.Header.Icon)
	}
	if card.Header.Badge != "approved" {
		t.Errorf("Badge = %q, want 'approved'", card.Header.Badge)
	}
}

func TestFeedbackToCard_changesRequested(t *testing.T) {
	fb := review.Feedback{
		ItemHead:    resolve.ItemHead{Author: resolve.Author{Name: "Reviewer"}},
		Content:     "Needs work",
		ReviewState: review.ReviewStateChangesRequested,
	}
	card := feedbackToCard(fb, "", true, false, nil)
	if card.Header.Icon != "✗" {
		t.Errorf("Icon = %q, want ✗", card.Header.Icon)
	}
	if card.Header.Badge != "requested changes" {
		t.Errorf("Badge = %q, want 'requested changes'", card.Header.Badge)
	}
}

func TestFeedbackToCard_suggestion(t *testing.T) {
	fb := review.Feedback{
		ItemHead:    resolve.ItemHead{Author: resolve.Author{Name: "Dev"}},
		Suggestion:  true,
		ReviewState: review.ReviewStateApproved,
	}
	card := feedbackToCard(fb, "", true, false, nil)
	if card.Header.Badge != "approved [suggestion]" {
		t.Errorf("Badge = %q, want 'approved [suggestion]'", card.Header.Badge)
	}

	fb2 := review.Feedback{
		ItemHead:   resolve.ItemHead{Author: resolve.Author{Name: "Dev"}},
		Suggestion: true,
	}
	card2 := feedbackToCard(fb2, "", true, false, nil)
	if card2.Header.Badge != "[suggestion]" {
		t.Errorf("Badge = %q, want '[suggestion]'", card2.Header.Badge)
	}
}

func TestFeedbackToCard_withFileLocation(t *testing.T) {
	fb := review.Feedback{
		ItemHead: resolve.ItemHead{Author: resolve.Author{Name: "Rev"}},
		Content:  "Fix this",
		File:     "main.go",
		NewLine:  42,
	}
	card := feedbackToCard(fb, "", true, false, nil)
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "main.go:42" {
			found = true
		}
	}
	if !found {
		t.Error("should include file:line in subtitle")
	}
}

func TestFeedbackToCard_withFileRange(t *testing.T) {
	fb := review.Feedback{
		ItemHead:   resolve.ItemHead{Author: resolve.Author{Name: "Rev"}},
		Content:    "Fix this block",
		File:       "main.go",
		NewLine:    10,
		NewLineEnd: 20,
	}
	card := feedbackToCard(fb, "", true, false, nil)
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "main.go:10-20" {
			found = true
		}
	}
	if !found {
		t.Error("should include file:line-end in subtitle")
	}
}

func TestFeedbackToCard_isMe(t *testing.T) {
	fb := review.Feedback{
		ItemHead: resolve.ItemHead{Author: resolve.Author{Name: "Me", Email: "me@test.com"}},
	}
	card := feedbackToCard(fb, "me@test.com", true, false, nil)
	if !card.Header.IsMe {
		t.Error("IsMe should be true when emails match")
	}

	card2 := feedbackToCard(fb, "other@test.com", true, false, nil)
	if card2.Header.IsMe {
		t.Error("IsMe should be false when emails differ")
	}
}

func TestReviewNotificationCardRenderer(t *testing.T) {
	tests := []struct {
		name     string
		notif    review.ReviewNotification
		wantIcon string
	}{
		{"fork-pr", review.ReviewNotification{Type: "fork-pr", Actor: resolve.Author{Name: "User"}, PRSubject: "PR"}, "△"},
		{"pr-merged", review.ReviewNotification{Type: "pr-merged", Actor: resolve.Author{Name: "User"}, PRSubject: "PR"}, "▲"},
		{"approved", review.ReviewNotification{Type: "approved", Actor: resolve.Author{Name: "User"}, Content: "LGTM"}, "✓"},
		{"changes-requested", review.ReviewNotification{Type: "changes-requested", Actor: resolve.Author{Name: "User"}, Content: "Fix"}, "✗"},
		{"feedback", review.ReviewNotification{Type: "feedback", Actor: resolve.Author{Name: "User"}, Content: "Note"}, "↩"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := reviewNotificationCardRenderer(tt.notif, nil)
			if card.Header.Icon != tt.wantIcon {
				t.Errorf("Icon = %q, want %q", card.Header.Icon, tt.wantIcon)
			}
		})
	}

	card := reviewNotificationCardRenderer("invalid", nil)
	if card.Header.Title != "Invalid notification" {
		t.Errorf("Title = %q for invalid type", card.Header.Title)
	}
}

func TestFirstSliceVal(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  string
	}{
		{"empty", nil, ""},
		{"empty slice", []string{}, ""},
		{"single", []string{"a"}, "a"},
		{"multiple", []string{"a", "b", "c"}, "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := firstSliceVal(tt.input)
			if got != tt.want {
				t.Errorf("firstSliceVal(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestBuildBranchOptions(t *testing.T) {
	branches := []string{"main", "develop", "feature/auth"}
	opts := buildBranchOptions(branches, nil)
	if len(opts) != 3 {
		t.Fatalf("len = %d, want 3", len(opts))
	}
	for i, b := range branches {
		if opts[i].Label != b || opts[i].Value != b {
			t.Errorf("opts[%d] = {%q, %q}, want {%q, %q}", i, opts[i].Label, opts[i].Value, b, b)
		}
	}
}

func TestBuildBranchOptionsWithForks(t *testing.T) {
	branches := []string{"main"}
	forkBranches := map[protocol.RepoID][]string{
		"https://github.com/alice/repo": {"main", "feature/x"},
	}
	opts := buildBranchOptions(branches, forkBranches)
	if len(opts) != 3 {
		t.Fatalf("len = %d, want 3", len(opts))
	}
	if opts[0].Label != "main" || opts[0].Value != "main" {
		t.Errorf("local branch: got {%q, %q}", opts[0].Label, opts[0].Value)
	}
	foundForkMain := false
	for _, opt := range opts[1:] {
		if opt.Value == "https://github.com/alice/repo#branch:main" && opt.Label == "https://github.com/alice/repo#branch:main" {
			foundForkMain = true
		}
	}
	if !foundForkMain {
		t.Errorf("fork branch not found in options: %+v", opts)
	}
}

func TestFormatBranchLabel(t *testing.T) {
	tests := []struct {
		ref  string
		want string
	}{
		{"main", "main"},
		{"#branch:main", "main"},
		{"https://github.com/alice/repo#branch:feature", "https://github.com/alice/repo#branch:feature"},
	}
	for _, tt := range tests {
		got := formatBranchLabel(tt.ref)
		if got != tt.want {
			t.Errorf("formatBranchLabel(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestBuildContributorOptions(t *testing.T) {
	contributors := []resolve.Author{
		{Name: "Alice", Email: "alice@test.com"},
		{Name: "", Email: "anon@test.com"},
	}
	opts := tuicore.ContributorOptions(contributors)
	if len(opts) != 2 {
		t.Fatalf("len = %d, want 2", len(opts))
	}
	if opts[0].Label != "Alice <alice@test.com>" {
		t.Errorf("opts[0].Label = %q", opts[0].Label)
	}
	if opts[0].Value != "alice@test.com" {
		t.Errorf("opts[0].Value = %q", opts[0].Value)
	}
	if opts[1].Label != "anon@test.com" {
		t.Errorf("opts[1].Label = %q, want email-only for empty name", opts[1].Label)
	}
}

func TestBuildIssueOptions(t *testing.T) {
	issues := []pm.Issue{
		{ItemHead: resolve.ItemHead{ID: "id1", Subject: "Bug fix"}},
		{ItemHead: resolve.ItemHead{ID: "id2", Subject: "Feature"}},
	}
	opts := buildIssueOptions(issues)
	if len(opts) != 2 {
		t.Fatalf("len = %d, want 2", len(opts))
	}
	if opts[0].Label != "Bug fix" || opts[0].Value != "id1" {
		t.Errorf("opts[0] = {%q, %q}", opts[0].Label, opts[0].Value)
	}
}

func TestPrCardRenderer_invalidType(t *testing.T) {
	card := prCardRenderer("not a PR", nil)
	if card.Header.Title != "Invalid pull request" {
		t.Errorf("Title = %q, want 'Invalid pull request'", card.Header.Title)
	}
}

// TestFeedbackCodeLocation: a new line opens the commit the feedback names in the workspace, else the head branch in its repository; an old line opens the base tip, and feedback without a file has no code link.
func TestFeedbackCodeLocation(t *testing.T) {
	pr := &review.PullRequest{Base: "#branch:main", BaseTip: "b45e12345678", Head: "https://forge.example/fork#branch:dark-mode"}
	reviewed := feedbackCodeLocation(review.Feedback{File: "src/a.go", NewLine: 4, NewLineEnd: 6, Commit: "c0ffee123456"}, pr)
	if reviewed == nil || reviewed.Param("url") != "" || reviewed.Param("branch") != "c0ffee123456" || reviewed.Param("path") != "src/a.go" || reviewed.Param("line") != "4" || reviewed.Param("lineEnd") != "6" {
		t.Errorf("new line with a commit = %+v, want the workspace at that commit, src/a.go lines 4-6", reviewed)
	}
	head := feedbackCodeLocation(review.Feedback{File: "src/a.go", NewLine: 4}, pr)
	if head == nil || head.Param("url") != "https://forge.example/fork" || head.Param("branch") != "dark-mode" || head.Param("line") != "4" {
		t.Errorf("new line without a commit or tip = %+v, want the head branch in its repository", head)
	}
	base := feedbackCodeLocation(review.Feedback{File: "src/a.go", OldLine: 9}, pr)
	if base == nil || base.Param("url") != "" || base.Param("branch") != "b45e12345678" || base.Param("line") != "9" {
		t.Errorf("old line = %+v, want the workspace at the base tip, line 9", base)
	}
	if loc := feedbackCodeLocation(review.Feedback{Content: "LGTM"}, pr); loc != nil {
		t.Errorf("feedback without a file = %+v, want no code link", loc)
	}
}

// TestPRLinks_relativeBranchOfTheRow: the card, the detail rows, the stack links, the tip links, the feedback file link and the target gate of a fork pull request read a relative head in the fork and a base by its URL in the workspace.
func TestPRLinks_relativeBranchOfTheRow(t *testing.T) {
	const ws, fork = "https://forge.example/team/app", "https://forge.example/fork/app"
	pr := review.PullRequest{ItemHead: resolve.ItemHead{ID: fork + "#commit:abcdef012345@gitmsg/review", Repository: fork, Subject: "Fix"}, State: review.PRStateOpen,
		Base: ws + "#branch:main", BaseTip: "b45e12345678", Head: "#branch:feature", HeadTip: "c0ffee123456"}
	at := func(loc *tuicore.Location) string {
		if loc == nil {
			return ""
		}
		return loc.Path + " " + loc.Param("url") + " " + loc.Param("branch") + " " + loc.Param("ref")
	}
	repoPath := tuicore.LocRepository("", "").Path
	headLoc, baseLoc := tuicore.LocRepository(fork, "feature"), tuicore.LocRepository(ws, "main")
	head, base := at(&headLoc), at(&baseLoc)
	headTip, baseTip := "/ref   "+fork+"#commit:c0ffee123456", "/ref   "+ws+"#commit:b45e12345678"
	var card []string
	for _, p := range prToCardWithOptions(pr, prToCardOptions{WorkspaceURL: ws}).Header.Subtitle {
		if p.Link != nil && p.Link.Path == repoPath && p.Link.Param("branch") != "" {
			card = append(card, at(p.Link))
		}
	}
	if strings.Join(card, ",") != base+","+head {
		t.Errorf("card links = %q, want the base %q and the head %q", card, base, head)
	}
	anchors := tuicore.NewAnchorCollector("t", -1)
	renderPRCard(&pr, 80, false, "", anchors, prCardOptions{workspaceURL: ws})
	var rows []string
	for _, z := range anchors.Zones() {
		if z.Location.Path == repoPath || z.Location.Path == "/ref" {
			loc := z.Location
			rows = append(rows, at(&loc))
		}
	}
	if strings.Join(rows, ",") != strings.Join([]string{base, baseTip, head, headTip}, ",") {
		t.Errorf("detail rows = %q, want base, base tip, head and head tip of their repositories", rows)
	}
	links := branchPairLinks(pr.Base, pr.Head, pr.Repository)
	pair := make([]string, 0, len(links))
	for _, l := range links {
		loc := l.Location
		pair = append(pair, at(&loc))
	}
	if strings.Join(pair, ",") != base+","+head {
		t.Errorf("stack links = %q, want the base and the head of their repositories", pair)
	}
	noTip := pr
	noTip.HeadTip = ""
	if loc := feedbackCodeLocation(review.Feedback{File: "a.go", NewLine: 4}, &noTip); loc == nil || loc.Param("url") != fork || loc.Param("branch") != "feature" {
		t.Errorf("feedback file link = %+v, want the head branch in the fork", loc)
	}
	oldForm := pr
	oldForm.Base = "#branch:main"
	for _, c := range []struct {
		pr   review.PullRequest
		want bool
	}{{pr, true}, {oldForm, false}} {
		v := &prDetailView{pr: &c.pr, ws: gitmsg.Workspace{RepoURL: ws}}
		if got := v.targetsWorkspace(); got != c.want {
			t.Errorf("targetsWorkspace of base %q = %v, want %v", c.pr.Base, got, c.want)
		}
	}
}

// TestPRToCard_baseInAnotherRepository: the card names a base in another repository by its identity with no scheme and its branch, and a head in the repository of the pull request by its branch.
func TestPRToCard_baseInAnotherRepository(t *testing.T) {
	pr := review.PullRequest{ItemHead: resolve.ItemHead{Repository: "https://forge.example/fork/app", Subject: "Fix"}, State: review.PRStateOpen,
		Base: "https://forge.example/team/app#branch:main", Head: "#branch:feature"}
	subtitle := prToCardWithOptions(pr, prToCardOptions{}).Header.Subtitle
	parts := make([]string, 0, len(subtitle))
	for _, p := range subtitle {
		parts = append(parts, p.Text)
	}
	if got := strings.Join(parts, "|"); !strings.Contains(got, "|forge.example/team/app:main ←|feature") {
		t.Errorf("subtitle = %q, want the base forge.example/team/app:main and the head feature", got)
	}
}

// TestPRDetail_closesInTheRepositoryOfThePullRequest opens a relative closes of a fork pull request in the fork, as depends-on does, in the anchors of the card and in the links of the detail.
func TestPRDetail_closesInTheRepositoryOfThePullRequest(t *testing.T) {
	const ws, fork = "https://forge.example/team/app", "https://forge.example/fork/app"
	pr := review.PullRequest{ItemHead: resolve.ItemHead{ID: fork + "#commit:abcdef012345@gitmsg/review", Repository: fork, Subject: "Fix"}, State: review.PRStateOpen,
		Base: ws + "#branch:main", Head: "#branch:feature", Closes: []string{"#commit:1a2b3c4d5e6f@gitmsg/pm"}, DependsOn: []string{"#commit:2b3c4d5e6f70@gitmsg/review"}}
	anchors := tuicore.NewAnchorCollector("t", -1)
	renderPRCard(&pr, 80, false, "", anchors, prCardOptions{workspaceURL: ws})
	v := newPRDetailView(t.TempDir())
	v.SetSize(120, 80)
	v.ws = gitmsg.Workspace{RepoURL: ws}
	v.pr = &pr
	v.buildSections()
	_, links := v.sectionList.ItemAnchors(0, 120)
	issuePath := tuicore.LocPMIssueDetail("").Path
	want := fork + "#commit:1a2b3c4d5e6f@gitmsg/pm"
	for name, locations := range map[string][]tuicore.Location{"card anchors": zoneLocations(anchors.Zones()), "detail links": linkLocations(links)} {
		var got []string
		for _, loc := range locations {
			if loc.Path == issuePath {
				got = append(got, loc.Param("issueID"))
			}
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("closes of the %s = %q, want %q", name, got, want)
		}
	}
	if loc := dependencyLocation(pr.DependsOn[0], pr.Repository); loc.Param("ref") != fork+"#commit:2b3c4d5e6f70@gitmsg/review" {
		t.Errorf("depends-on link = %+v, want the pull request of the fork", loc)
	}
}

// zoneLocations returns the location of each zone.
func zoneLocations(zones []tuicore.CardLinkZone) []tuicore.Location {
	out := make([]tuicore.Location, 0, len(zones))
	for _, z := range zones {
		out = append(out, z.Location)
	}
	return out
}

// linkLocations returns the location of each link.
func linkLocations(links []tuicore.CardLink) []tuicore.Location {
	out := make([]tuicore.Location, 0, len(links))
	for _, l := range links {
		out = append(out, l.Location)
	}
	return out
}

// TestPRCard_stateOfAMergedDraft: the card of a pull request with the draft flag shows draft only while it is open, as the detail does, also for a row of the search that carries the flag of the column.
func TestPRCard_stateOfAMergedDraft(t *testing.T) {
	for _, c := range []struct {
		state review.PRState
		want  string
	}{{review.PRStateOpen, "draft"}, {review.PRStateMerged, "merged"}, {review.PRStateClosed, "closed"}} {
		card := prToCardWithOptions(review.PullRequest{ItemHead: resolve.ItemHead{ID: "#commit:aaa000000001"}, State: c.state, IsDraft: true}, prToCardOptions{})
		parts := make([]string, 0, len(card.Header.Subtitle))
		for _, p := range card.Header.Subtitle {
			parts = append(parts, p.Text)
		}
		if !slices.Contains(parts, c.want) {
			t.Errorf("card of a %s pull request with the draft flag = %q, want %q", c.state, parts, c.want)
		}
	}
}
