// versions_test.go - Tests for the rows of the version history of a pull request and the merge gate that reads them
package review

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// versionCaseRow is one row of a history case: a proposal of the fork or a version of the owner, its head-tip and the minute of its time.
type versionCaseRow struct {
	proposal bool
	accepted bool
	head     string
	minute   int
}

// versionCases are the histories of the gate and label tests, each with its rows in the order of their time.
var versionCases = []struct {
	name string
	rows []versionCaseRow
}{
	{"oneVersion", []versionCaseRow{{head: "aa", minute: 0}}},
	{"twoVersions", []versionCaseRow{{head: "aa", minute: 0}, {head: "bb", minute: 10}}},
	{"fiveVersions", []versionCaseRow{{head: "aa", minute: 0}, {head: "bb", minute: 10}, {head: "bb", minute: 20}, {head: "cc", minute: 30}, {head: "dd", minute: 40}}},
	{"pendingProposalInTheMiddle", []versionCaseRow{{head: "aa", minute: 0}, {proposal: true, head: "bb", minute: 10}, {head: "cc", minute: 20}}},
	{"pendingProposalAtTheEnd", []versionCaseRow{{head: "aa", minute: 0}, {head: "bb", minute: 10}, {proposal: true, head: "cc", minute: 20}}},
	{"acceptedProposal", []versionCaseRow{{head: "aa", minute: 0}, {proposal: true, accepted: true, head: "bb", minute: 10}}},
	{"acceptedProposalThenAVersion", []versionCaseRow{{head: "aa", minute: 0}, {proposal: true, accepted: true, head: "bb", minute: 10}, {head: "bb", minute: 20}}},
	{"proposalOlderThanTheOriginal", []versionCaseRow{{head: "aa", minute: 0}, {proposal: true, head: "bb", minute: -10}, {head: "cc", minute: 10}}},
}

// versionCaseTime is the time of minute 0 of each case.
var versionCaseTime = time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)

// insertVersionCase caches the pull request and the edits of a case under its own repository, and returns the workspace of the owner and the reference of the pull request.
func insertVersionCase(t *testing.T, n int, rows []versionCaseRow) (gitmsg.Workspace, string) {
	t.Helper()
	owner := protocol.RepoID(fmt.Sprintf("https://forge.example/owner/case%d", n))
	fork := protocol.RepoID(fmt.Sprintf("https://forge.example/fork/case%d", n))
	prHash := fmt.Sprintf("0f%02d00000000", n)
	header := func(head, edits string) string {
		fields := "ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:feature\"; head-tip=\"0f" + head + "\""
		if edits != "" {
			fields += "; edits=\"" + edits + "\""
		}
		return "Add feature\n\nGitMsg: " + fields + "; v=\"0.1.0\""
	}
	var commits []cache.Commit
	var accepted []protocol.CommitKey
	for i, r := range rows {
		at := versionCaseTime.Add(time.Duration(r.minute) * time.Minute)
		switch {
		case i == 0:
			commits = append(commits, cache.Commit{Hash: prHash, RepoURL: owner, Branch: reviewTestBranch, AuthorName: "O", AuthorEmail: "o@test.com", Message: header(r.head, ""), Timestamp: at})
		case r.proposal:
			hash := fmt.Sprintf("0f%02d000000%02d", n, i)
			commits = append(commits, cache.Commit{Hash: hash, RepoURL: fork, Branch: reviewTestBranch, AuthorName: "F", AuthorEmail: "f@test.com", Message: header(r.head, string(owner)+"#commit:"+prHash+"@"+reviewTestBranch), Timestamp: at})
			if r.accepted {
				accepted = append(accepted, protocol.CommitKey{RepoURL: fork, Hash: hash})
			}
		default:
			commits = append(commits, cache.Commit{Hash: fmt.Sprintf("0f%02d000000%02d", n, i), RepoURL: owner, Branch: reviewTestBranch, AuthorName: "O", AuthorEmail: "o@test.com", Message: header(r.head, "#commit:"+prHash+"@"+reviewTestBranch), Timestamp: at})
		}
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	for _, key := range accepted {
		if err := cache.RecordAcceptance(key); err != nil {
			t.Fatalf("RecordAcceptance: %v", err)
		}
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: owner, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: "#branch:feature"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	return gitmsg.Workspace{RepoURL: owner, Dir: t.TempDir()}, string(owner) + "#commit:" + prHash + "@" + reviewTestBranch
}

// gateResult gives the current row of the gate, the reviewed row, the head and code change of a review at each minute, the stale flags of the version-aware reviews and the stale approvers, as one line.
func gateResult(t *testing.T, n int, rows []versionCaseRow) string {
	t.Helper()
	ws, prID := insertVersionCase(t, n, rows)
	versions := GetPRVersions(ws, prID)
	if !versions.Success {
		t.Fatalf("GetPRVersions: %s", versions.Error.Message)
	}
	current := currentVersionOf(versions.Data)
	parts := make([]string, 0, 16)
	parts = append(parts, fmt.Sprintf("current=%d", current))
	owner := protocol.ParseRef(prID).Repository
	prHash := protocol.ParseRef(prID).Value
	for i, minute := range []int{-20, -5, 5, 15, 25, 35, 45} {
		at := versionCaseTime.Add(time.Duration(minute) * time.Minute)
		reviewed, headChanged, codeChanged := reviewedVersionOf(ws, versions.Data, current, at)
		parts = append(parts, fmt.Sprintf("%d:%d/%v/%v", minute, reviewed, headChanged, codeChanged))
		insertFeedbackAt(t, string(owner), string(owner), prHash, fmt.Sprintf("0e%02d000000%02d", n, i), fmt.Sprintf("r%d@test.com", i), "approved", at)
	}
	reviews := GetVersionAwareReviews(ws, prID)
	if !reviews.Success {
		t.Fatalf("GetVersionAwareReviews: %s", reviews.Error.Message)
	}
	for _, r := range reviews.Data {
		parts = append(parts, fmt.Sprintf("%s:%v/%v/%v", r.ReviewerEmail, r.Stale, r.HeadChanged, r.CodeChanged))
	}
	pr := GetPR(ws, prID)
	if !pr.Success {
		t.Fatalf("GetPR: %s", pr.Error.Message)
	}
	feedback := GetFeedbackForPR(ws, prKeyOf(pr.Data))
	if !feedback.Success {
		t.Fatalf("GetFeedbackForPR: %s", feedback.Error.Message)
	}
	parts = append(parts, "stale="+strings.Join(staleApprovers(ws, feedback.Data, owner, []string{"r1@test.com"}, versions.Data), ","))
	return strings.Join(parts, " ")
}

// TestMergeGate_equalBeforeTheFold checks that the merge gate and the version-aware reviews give, on each case, the result that they gave before the number and the label of a row came from resolve.HistoryLabels.
func TestMergeGate_equalBeforeTheFold(t *testing.T) {
	setupTestDB(t)
	want := map[string]string{
		"oneVersion":                   "current=0 -20:0/false/false -5:0/false/false 5:0/false/false 15:0/false/false 25:0/false/false 35:0/false/false 45:0/false/false r0@test.com:false/false/false r1@test.com:false/false/false r2@test.com:false/false/false r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=",
		"twoVersions":                  "current=1 -20:0/true/true -5:0/true/true 5:0/true/true 15:1/false/false 25:1/false/false 35:1/false/false 45:1/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
		"fiveVersions":                 "current=4 -20:0/true/true -5:0/true/true 5:0/true/true 15:1/true/true 25:2/true/true 35:3/true/true 45:4/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:true/true/true r4@test.com:true/true/true r5@test.com:true/true/true r6@test.com:false/false/false stale=r1@test.com",
		"pendingProposalInTheMiddle":   "current=2 -20:0/true/true -5:0/true/true 5:0/true/true 15:0/true/true 25:2/false/false 35:2/false/false 45:2/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:true/true/true r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
		"pendingProposalAtTheEnd":      "current=1 -20:0/true/true -5:0/true/true 5:0/true/true 15:1/false/false 25:1/false/false 35:1/false/false 45:1/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
		"acceptedProposal":             "current=1 -20:0/true/true -5:0/true/true 5:0/true/true 15:1/false/false 25:1/false/false 35:1/false/false 45:1/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
		"acceptedProposalThenAVersion": "current=2 -20:0/true/true -5:0/true/true 5:0/true/true 15:1/false/false 25:2/false/false 35:2/false/false 45:2/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
		"proposalOlderThanTheOriginal": "current=2 -20:0/true/true -5:0/true/true 5:0/true/true 15:2/false/false 25:2/false/false 35:2/false/false 45:2/false/false r0@test.com:true/true/true r1@test.com:true/true/true r2@test.com:true/true/true r3@test.com:false/false/false r4@test.com:false/false/false r5@test.com:false/false/false r6@test.com:false/false/false stale=r1@test.com",
	}
	for n, c := range versionCases {
		t.Run(c.name, func(t *testing.T) {
			got := gateResult(t, n, c.rows)
			if w, ok := want[c.name]; !ok || got != w {
				t.Errorf("gate of %s =\n%q\nwant\n%q", c.name, got, w)
			}
		})
	}
}

// TestGetPRVersions_labelsOfTheOneRule checks that the number and the label of each row of GetPRVersions are those of resolve.HistoryLabels on the same rows, and that the JSON of a proposal row has no number.
func TestGetPRVersions_labelsOfTheOneRule(t *testing.T) {
	setupTestDB(t)
	for n, c := range versionCases {
		t.Run(c.name, func(t *testing.T) {
			ws, prID := insertVersionCase(t, n, c.rows)
			versions := GetPRVersions(ws, prID)
			if !versions.Success || len(versions.Data) != len(c.rows) {
				t.Fatalf("GetPRVersions = %+v, want %d rows", versions, len(c.rows))
			}
			proposal := make([]bool, len(versions.Data))
			for i, v := range versions.Data {
				proposal[len(versions.Data)-1-i] = v.IsProposal
			}
			labels := resolve.HistoryLabels(proposal, true)
			for i, v := range versions.Data {
				want := labels[len(versions.Data)-1-i]
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatalf("json.Marshal: %v", err)
				}
				if v.Number != want.Number || v.Label != want.Label || strings.Contains(string(data), `"number"`) != (want.Number != 0) {
					t.Errorf("row %d = %d %s, JSON %s, want %d %s", i, v.Number, v.Label, data, want.Number, want.Label)
				}
			}
		})
	}
}

// TestComparePRVersions_namesARow checks the rule of a value of the compare: a canonical decimal from 1 of fewer than 7 characters is a version number, else a hexadecimal value of 7 or more characters names a row by the prefix of its first 12 characters in any case; the form check comes before the read of the pull request.
func TestComparePRVersions_namesARow(t *testing.T) {
	setupTestDB(t)
	const owner, fork = "https://forge.example/owner/compare", "https://forge.example/fork/compare"
	const prHash = "0e9900000000"
	header := func(edits string) string {
		return "Add feature\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base-tip=\"0e99000000aa\"; head-tip=\"0e99000000bb\"; " + edits + "v=\"0.1.0\""
	}
	edits := "edits=\"#commit:" + prHash + "@" + reviewTestBranch + "\"; "
	proposal := "edits=\"" + owner + "#commit:" + prHash + "@" + reviewTestBranch + "\"; "
	rows := []struct{ repo, hash, edits string }{
		{owner, prHash, ""},
		{owner, "0e9900000001", edits},
		{fork, "1234567111aa", proposal},
		{owner, "0e9900000002", edits},
		{fork, "1234567222bb", proposal},
		{owner, "0e98000000aa", ""},
	}
	commits := make([]cache.Commit, 0, len(rows))
	for i, c := range rows {
		commits = append(commits, cache.Commit{Hash: c.hash, RepoURL: protocol.RepoID(c.repo), Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: header(c.edits), Timestamp: versionCaseTime.Add(time.Duration(i) * time.Minute)})
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: owner, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	ws, prID := gitmsg.Workspace{RepoURL: owner, Dir: t.TempDir()}, owner+"#commit:"+prHash+"@"+reviewTestBranch
	for _, row := range []struct{ value, want, text string }{
		{"1", prHash, ""},
		{"3", "0e9900000002", ""},
		{"0", result.InvalidArgument, "give a version number or a hash prefix of 7 or more characters"},
		{"-1", result.InvalidArgument, ""},
		{" 1", result.InvalidArgument, ""},
		{"1.0", result.InvalidArgument, ""},
		{"0x1", result.InvalidArgument, ""},
		{"v2", result.InvalidArgument, ""},
		{"latest", result.InvalidArgument, ""},
		{"", result.InvalidArgument, ""},
		{"01", result.InvalidArgument, ""},
		{"+1", result.InvalidArgument, ""},
		{"0000001", "INVALID_VERSION", "names no row of the pull request"},
		{"4", "INVALID_VERSION", "version 4 is out of range 1-3"},
		{"99", "INVALID_VERSION", "version 99 is out of range 1-3"},
		{"9999999", "INVALID_VERSION", "names no row of the pull request"},
		{"1234567111", "1234567111aa", ""},
		{"0e9900", result.InvalidArgument, ""},
		{"0e99000000016c0ffee0000000000000000000000", "0e9900000001", ""},
		{"1234567111AA", "1234567111aa", ""},
		{"1234567", "INVALID_VERSION", "names 2 rows of the pull request: give a longer hash prefix"},
		{"0e98000000aa", "INVALID_VERSION", "names no row of the pull request"},
		{"current", result.InvalidArgument, ""},
		{"original", result.InvalidArgument, ""},
		{"proposal", result.InvalidArgument, ""},
	} {
		res := ComparePRVersions(ws, t.TempDir(), prID, row.value, "2")
		got, text := res.Data.From.CommitHash, ""
		if !res.Success {
			got, text = res.Error.Code, res.Error.Message
		}
		if got != row.want || !strings.Contains(text, row.text) {
			t.Errorf("ComparePRVersions(%q) = %s %q, want %s with %q", row.value, got, text, row.want, row.text)
		}
		if res.Success && (res.Data.To.CommitHash != "0e9900000001" || res.Data.RangeDiff != "") {
			t.Errorf("ComparePRVersions(%q) to = %+v, want version 2 with no range-diff", row.value, res.Data)
		}
	}
	if res := ComparePRVersions(ws, t.TempDir(), owner+"#commit:0e97000000aa@"+reviewTestBranch, "0", "2"); res.Success || res.Error.Code != result.InvalidArgument {
		t.Errorf("ComparePRVersions() of a value of a wrong form on no pull request = %+v, want INVALID_ARGUMENT before the read", res)
	}
}
