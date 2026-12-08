// import_test.go - Tests for pure helpers in import pipeline
package importpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

func TestBuildOrigin(t *testing.T) {
	ts := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	got := buildOrigin("Alice", "alice@example.com", ts, "github", "https://github.com/user/repo", "issues/42")
	if got == nil {
		t.Fatal("buildOrigin returned nil")
	}
	if got.AuthorName != "Alice" {
		t.Errorf("AuthorName = %q", got.AuthorName)
	}
	if got.AuthorEmail != "alice@example.com" {
		t.Errorf("AuthorEmail = %q", got.AuthorEmail)
	}
	if got.Platform != "github" {
		t.Errorf("Platform = %q", got.Platform)
	}
	if got.Time != "2024-06-15T12:00:00Z" {
		t.Errorf("Time = %q", got.Time)
	}
	if got.URL != "https://github.com/user/repo/issues/42" {
		t.Errorf("URL = %q", got.URL)
	}
}

func TestBuildOrigin_AllEmpty(t *testing.T) {
	got := buildOrigin("", "", time.Time{}, "github", "", "")
	if got != nil {
		t.Errorf("buildOrigin with all empty fields should return nil, got %+v", got)
	}
}

func TestBuildOrigin_ZeroTime(t *testing.T) {
	got := buildOrigin("Alice", "alice@example.com", time.Time{}, "github", "", "")
	if got == nil {
		t.Fatal("buildOrigin returned nil")
	}
	if got.Time != "" {
		t.Errorf("Time should be empty for zero time, got %q", got.Time)
	}
}

func TestBuildOrigin_EmptyPath(t *testing.T) {
	ts := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	got := buildOrigin("Bob", "bob@example.com", ts, "gitlab", "https://gitlab.com/org/repo", "")
	if got == nil {
		t.Fatal("buildOrigin returned nil")
	}
	if got.URL != "" {
		t.Errorf("URL should be empty when path is empty, got %q", got.URL)
	}
}

func TestBuildStateChangeOrigin(t *testing.T) {
	ts := time.Date(2024, 7, 1, 8, 0, 0, 0, time.UTC)
	got := buildStateChangeOrigin("Bob", "bob@example.com", ts, "github", "https://github.com/user/repo", "pull/10")
	if got == nil {
		t.Fatal("buildStateChangeOrigin returned nil")
	}
	if got.AuthorName != "Bob" || got.AuthorEmail != "bob@example.com" {
		t.Errorf("author mismatch: %q %q", got.AuthorName, got.AuthorEmail)
	}
	if got.URL != "https://github.com/user/repo/pull/10" {
		t.Errorf("URL = %q", got.URL)
	}
}

func TestBuildStateChangeOrigin_AllEmpty(t *testing.T) {
	got := buildStateChangeOrigin("", "", time.Time{}, "github", "", "")
	if got != nil {
		t.Errorf("buildStateChangeOrigin with all empty should return nil, got %+v", got)
	}
}

func TestToPMLabels(t *testing.T) {
	input := []string{"kind/bug", "area/networking", "unscoped", "/lead", "a/b/c"}
	got := toPMLabels(input)
	want := []pm.Label{
		{Scope: "kind", Value: "bug"},
		{Scope: "area", Value: "networking"},
		{Value: "unscoped"},
		{Value: "/lead"},
		{Scope: "a", Value: "b/c"},
	}
	if len(got) != len(want) {
		t.Fatalf("toPMLabels len = %d, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("toPMLabels[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestToPMLabels_Empty(t *testing.T) {
	got := toPMLabels(nil)
	if len(got) != 0 {
		t.Errorf("toPMLabels(nil) = %v, want empty", got)
	}
}

func TestStatsTotal(t *testing.T) {
	s := Stats{Milestones: 2, Issues: 5, Releases: 1, Forks: 3, PRs: 4, Posts: 10, Comments: 20}
	if got := s.Total(); got != 45 {
		t.Errorf("Total() = %d, want 45", got)
	}
}

func TestParseEmailMap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "emails.txt")
	content := "# comment\nalice=alice@example.com\n\nbob=bob@example.com\n"
	os.WriteFile(path, []byte(content), 0644)
	got, err := ParseEmailMap(path)
	if err != nil {
		t.Fatalf("ParseEmailMap: %v", err)
	}
	if got["alice"] != "alice@example.com" {
		t.Errorf("alice = %q", got["alice"])
	}
	if got["bob"] != "bob@example.com" {
		t.Errorf("bob = %q", got["bob"])
	}
	if len(got) != 2 {
		t.Errorf("len = %d, want 2", len(got))
	}
}

func TestParseEmailMap_InvalidFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.txt")
	os.WriteFile(path, []byte("no-equals-sign\n"), 0644)
	_, err := ParseEmailMap(path)
	if err == nil {
		t.Error("expected error for invalid format")
	}
}

func TestParseEmailMap_EmptyValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.txt")
	os.WriteFile(path, []byte("alice=\n"), 0644)
	_, err := ParseEmailMap(path)
	if err == nil {
		t.Error("expected error for empty email")
	}
}

func TestParseEmailMap_FileNotFound(t *testing.T) {
	_, err := ParseEmailMap("/nonexistent/path")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestDetectStackEdges_LinearStack(t *testing.T) {
	prs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "main", HeadBranch: "auth-middleware"},
		{ExternalID: "2", Number: 2, State: "open", BaseBranch: "auth-middleware", HeadBranch: "auth-routes"},
		{ExternalID: "3", Number: 3, State: "open", BaseBranch: "auth-routes", HeadBranch: "auth-tests"},
	}
	edges := detectStackEdges(prs)
	if len(edges) != 2 {
		t.Fatalf("expected 2 edges, got %d: %+v", len(edges), edges)
	}
	// PR2 depends on PR1
	if edges[0].ChildExternalID != "2" || edges[0].ParentExternalID != "1" {
		t.Errorf("edge[0] = %+v, want child=2 parent=1", edges[0])
	}
	// PR3 depends on PR2
	if edges[1].ChildExternalID != "3" || edges[1].ParentExternalID != "2" {
		t.Errorf("edge[1] = %+v, want child=3 parent=2", edges[1])
	}
}

func TestDetectStackEdges_PlatformAgnostic(t *testing.T) {
	// Same branch topology imported from GitLab should yield identical edges.
	// ExternalID format differs per platform (GitHub: PR number, GitLab: MR IID) but
	// detectStackEdges only cares about the branch structure.
	gitlabPRs := []ImportPR{
		{ExternalID: "101", Number: 101, State: "open", BaseBranch: "main", HeadBranch: "feature-a"},
		{ExternalID: "102", Number: 102, State: "open", BaseBranch: "feature-a", HeadBranch: "feature-b"},
	}
	githubPRs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "main", HeadBranch: "feature-a"},
		{ExternalID: "2", Number: 2, State: "open", BaseBranch: "feature-a", HeadBranch: "feature-b"},
	}
	gitlabEdges := detectStackEdges(gitlabPRs)
	githubEdges := detectStackEdges(githubPRs)
	if len(gitlabEdges) != 1 || len(githubEdges) != 1 {
		t.Fatalf("both platforms should produce 1 edge each, got gitlab=%d github=%d", len(gitlabEdges), len(githubEdges))
	}
	if gitlabEdges[0].ChildExternalID != "102" || gitlabEdges[0].ParentExternalID != "101" {
		t.Errorf("gitlab edge = %+v", gitlabEdges[0])
	}
	if githubEdges[0].ChildExternalID != "2" || githubEdges[0].ParentExternalID != "1" {
		t.Errorf("github edge = %+v", githubEdges[0])
	}
}

func TestDetectStackEdges_ExcludesForks(t *testing.T) {
	prs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "main", HeadBranch: "feature-a"},
		{ExternalID: "2", Number: 2, State: "open", BaseBranch: "feature-a", HeadBranch: "feature-b", HeadRepo: "https://gitlab.com/fork/repo"},
	}
	edges := detectStackEdges(prs)
	if len(edges) != 0 {
		t.Errorf("fork PR should not produce stack edge, got %+v", edges)
	}
}

func TestDetectStackEdges_ExcludesClosed(t *testing.T) {
	prs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "main", HeadBranch: "feature-a"},
		{ExternalID: "2", Number: 2, State: "closed", BaseBranch: "feature-a", HeadBranch: "feature-b"},
		{ExternalID: "3", Number: 3, State: "merged", BaseBranch: "feature-a", HeadBranch: "feature-c"},
	}
	edges := detectStackEdges(prs)
	if len(edges) != 0 {
		t.Errorf("closed/merged PRs should not produce stack edges, got %+v", edges)
	}
}

func TestDetectStackEdges_NoSelfReference(t *testing.T) {
	// A PR whose base matches its own head (degenerate/invalid data) must not self-link.
	prs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "feature-a", HeadBranch: "feature-a"},
	}
	edges := detectStackEdges(prs)
	if len(edges) != 0 {
		t.Errorf("self-referencing PR should not produce edge, got %+v", edges)
	}
}

func TestDetectStackEdges_Empty(t *testing.T) {
	if edges := detectStackEdges(nil); edges != nil {
		t.Errorf("nil input should return nil, got %+v", edges)
	}
	if edges := detectStackEdges([]ImportPR{}); edges != nil {
		t.Errorf("empty input should return nil, got %+v", edges)
	}
}

func TestPlatformCommentFragment(t *testing.T) {
	cases := []struct{ platform, commentID, want string }{
		{"github", "123456", "#issuecomment-123456"},
		{"gitlab", "555", "#note_555"},
		{"gitea", "42", "#issuecomment-42"},
	}
	for _, c := range cases {
		got := platformCommentFragment(c.platform, c.commentID)
		if got != c.want {
			t.Errorf("platformCommentFragment(%q, %q) = %q, want %q", c.platform, c.commentID, got, c.want)
		}
	}
}

func TestSortByItemAndTime(t *testing.T) {
	t1 := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)
	comments := []ImportComment{
		{ExternalID: "c", PostID: "2", CreatedAt: t3},
		{ExternalID: "a", PostID: "1", CreatedAt: t2},
		{ExternalID: "b", PostID: "2", CreatedAt: t1},
		{ExternalID: "d", PostID: "1", CreatedAt: t1},
	}
	got := sortByItemAndTime(comments)
	wantOrder := []string{"d", "a", "b", "c"}
	for i, want := range wantOrder {
		if got[i].ExternalID != want {
			t.Errorf("sorted[%d] = %q, want %q", i, got[i].ExternalID, want)
		}
	}
	// Input must be untouched
	if comments[0].ExternalID != "c" {
		t.Errorf("input slice was mutated: %+v", comments)
	}
}

func TestExecuteItemComments_DryRun(t *testing.T) {
	mapping := &MappingFile{Source: "github", Items: map[string]MappedItem{
		"github:issue:1":           {Hash: "aaa111222333", Branch: "gitmsg/pm", Type: "issue"},
		"github:issue-comment:900": {Hash: "bbb444555666", Branch: "gitmsg/social", Type: "issue-comment"},
	}}
	comments := []ImportComment{
		{ExternalID: "900", PostID: "1", Content: "already imported"},
		{ExternalID: "901", PostID: "1", Content: "new comment on mapped issue"},
		{ExternalID: "902", PostID: "2", Content: "comment on issue in plan"},
		{ExternalID: "903", PostID: "3", Content: "comment on unknown issue"},
	}
	parentContent := map[string]social.SocialItem{"2": {Content: "Issue two\n\nBody"}}
	stats := executeItemComments(Options{DryRun: true}, comments, mapping, "issue", "issue-comment", "pm", "issue", parentContent)
	if stats.Comments != 2 {
		t.Errorf("Comments = %d, want 2", stats.Comments)
	}
	if stats.Skipped != 2 {
		t.Errorf("Skipped = %d, want 2", stats.Skipped)
	}
}

func TestSkipByUpdatedAt(t *testing.T) {
	updatedAt := time.Date(2024, 7, 2, 8, 30, 0, 0, time.UTC)
	mapping := &MappingFile{Source: "github", Items: map[string]MappedItem{
		"github:issue:1":        {Hash: "aaa111222333", Branch: "gitmsg/pm", Type: "issue"},
		"github:issue:2":        {Hash: "bbb444555666", Branch: "gitmsg/pm", Type: "issue"},
		"github:milestone:v1.0": {Hash: "ccc777888999", Branch: "gitmsg/pm", Type: "milestone"},
	}}
	mapping.SetUpdatedAt("github:issue:1", updatedAt)
	mapping.SetUpdatedAt("github:milestone:v1.0", updatedAt)
	if !skipByUpdatedAt(mapping, "github:issue:1", updatedAt) {
		t.Error("an item whose platform time matches the mapping was not skipped")
	}
	if skipByUpdatedAt(mapping, "github:issue:1", updatedAt.Add(time.Hour)) {
		t.Error("an edited item was skipped")
	}
	// An adapter that decodes no platform time leaves every mapped item to the field comparison.
	if skipByUpdatedAt(mapping, "github:issue:1", time.Time{}) {
		t.Error("an item with no platform time was skipped")
	}
	if skipByUpdatedAt(mapping, "github:issue:2", updatedAt) {
		t.Error("an item with no stored time was skipped")
	}
	key := MappingKey("github", "milestone", "v1.0")
	if !skipByUpdatedAt(mapping, key, updatedAt) {
		t.Error("a milestone whose platform time matches the mapping was not skipped")
	}
	if skipByUpdatedAt(mapping, key, updatedAt.Add(time.Hour)) {
		t.Error("an edited milestone was skipped")
	}
}

func TestJoinTitleBody(t *testing.T) {
	if got := joinTitleBody("Title", "Body"); got != "Title\n\nBody" {
		t.Errorf("joinTitleBody = %q", got)
	}
	if got := joinTitleBody("Title", ""); got != "Title" {
		t.Errorf("joinTitleBody empty body = %q", got)
	}
}

func TestDetectStackEdges_NoMatch(t *testing.T) {
	// Two PRs targeting main independently — no stack relationship.
	prs := []ImportPR{
		{ExternalID: "1", Number: 1, State: "open", BaseBranch: "main", HeadBranch: "feature-a"},
		{ExternalID: "2", Number: 2, State: "open", BaseBranch: "main", HeadBranch: "feature-b"},
	}
	edges := detectStackEdges(prs)
	if len(edges) != 0 {
		t.Errorf("independent PRs should not produce edges, got %+v", edges)
	}
}

// orderIDs returns the external IDs of issues in order.
func orderIDs(issues []ImportIssue) string {
	ids := make([]string, len(issues))
	for i, issue := range issues {
		ids[i] = issue.ExternalID
	}
	return strings.Join(ids, ",")
}

func TestIssueOrderTopDown(t *testing.T) {
	tests := []struct {
		name   string
		issues []ImportIssue
		want   string
	}{
		{"flat", []ImportIssue{{ExternalID: "1"}, {ExternalID: "2"}}, "1,2"},
		{"chain", []ImportIssue{{ExternalID: "3", ParentID: "2"}, {ExternalID: "2", ParentID: "1"}, {ExternalID: "1"}}, "1,2,3"},
		{"wide tree", []ImportIssue{{ExternalID: "2", ParentID: "1"}, {ExternalID: "3", ParentID: "1"}, {ExternalID: "1"}, {ExternalID: "4", ParentID: "2"}}, "1,2,3,4"},
		{"missing parent", []ImportIssue{{ExternalID: "2", ParentID: "9"}, {ExternalID: "1"}}, "2,1"},
		{"cycle", []ImportIssue{{ExternalID: "1", ParentID: "2"}, {ExternalID: "2", ParentID: "1"}, {ExternalID: "3"}}, "3,1,2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := orderIDs(issueOrderTopDown(tt.issues)); got != tt.want {
				t.Errorf("issueOrderTopDown() = %s, want %s", got, tt.want)
			}
		})
	}
}

// TestEnsureCommitPresent_fetchesAnAbsentCommit: a merge commit that only the source repository has is fetched into the workspace under a local ref.
func TestEnsureCommitPresent_fetchesAnAbsentCommit(t *testing.T) {
	opts := newRunOptions(t)
	source := t.TempDir()
	avatarGit(t, source, "Source", "source@example.com", "init", "-q", "-b", "main")
	avatarGit(t, source, "Source", "source@example.com", "commit", "-q", "--allow-empty", "-m", "base")
	avatarGit(t, source, "Source", "source@example.com", "commit", "-q", "--allow-empty", "-m", "merge")
	sha, err := git.ExecGit(source, []string{"rev-parse", "HEAD"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	if git.CommitExists(opts.Workspace.Dir, sha.Stdout) {
		t.Fatal("the workspace has the commit before the fetch")
	}
	ensureCommitPresent(opts.Workspace, protocol.Address(source), sha.Stdout)
	if !git.CommitExists(opts.Workspace.Dir, sha.Stdout) {
		t.Error("the commit is not in the workspace after ensureCommitPresent")
	}
	if ref, err := git.ReadRef(opts.Workspace.Dir, "refs/gitsocial/import/merge/"+sha.Stdout); err != nil || !strings.HasPrefix(sha.Stdout, ref) {
		t.Errorf("the local ref = %q, %v", ref, err)
	}
}
