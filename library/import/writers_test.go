// writers_test.go - Tests of the edits that an import writes through the writers of the extensions
package importpkg

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	releasepkg "github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// nextRun returns the options of a following --update command, with the workspace value read again as the CLI does, in the same second or a later one.
func nextRun(opts Options) Options {
	opts.Workspace = gitmsg.ReadWorkspace(opts.Workspace.Dir)
	opts.Update = true
	return opts
}

// emptyPlans returns an adapter with an empty plan of each extension.
func emptyPlans() *fakeAdapter {
	return &fakeAdapter{pmPlan: &PMPlan{}, relPlan: &ReleasePlan{}, revPlan: &ReviewPlan{}, socPlan: &SocialPlan{}}
}

// editCounts returns the count of the edit commits of each item on a branch, keyed by the hash of the item.
func editCounts(t *testing.T, dir, branch string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, c := range branchCommits(t, dir, branch) {
		msg := protocol.ParseMessage(c.Message)
		if msg == nil || msg.Header.Fields["edits"] == "" {
			continue
		}
		counts[protocol.ParseRef(msg.Header.Fields["edits"]).Value[:12]]++
	}
	return counts
}

// mappedHash returns the hash that the mapping holds for an item.
func mappedHash(t *testing.T, opts Options, kind, id string) string {
	t.Helper()
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	hash := mapping.GetHash(MappingKey("github", kind, id))
	if len(hash) < 12 {
		t.Fatalf("no mapped hash for %s %s", kind, id)
	}
	return hash[:12]
}

// stackedPlan returns an adapter with a parent issue, a closed sub-issue with a link, a closed milestone, an open pull request, an open pull request stacked on it and a merged pull request.
func stackedPlan() *fakeAdapter {
	a := emptyPlans()
	a.pmPlan.Milestones = []ImportMilestone{{ExternalID: "v1", Number: 1, Title: "v1", State: "closed", CreatedAt: fakeCreatedAt}}
	a.pmPlan.Issues = []ImportIssue{
		{ExternalID: "1", Number: 1, Title: "Parent", State: "open", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "2", Number: 2, Title: "Child", State: "closed", ParentID: "1", BlocksIDs: []string{"1"}, MilestoneID: "v1", Labels: []string{"bug"},
			AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt, ClosedByName: "B", ClosedByEmail: "b@example.com"},
	}
	a.revPlan.PRs = []ImportPR{
		{ExternalID: "1", Number: 1, Title: "A", State: "open", BaseBranch: "main", HeadBranch: "feature/a", BaseSHA: "1111111111111111", HeadSHA: "2222222222222222", CreatedAt: fakeCreatedAt},
		{ExternalID: "2", Number: 2, Title: "B", State: "open", IsDraft: true, BaseBranch: "feature/a", HeadBranch: "feature/b", BaseSHA: "2222222222222222", HeadSHA: "3333333333333333", CreatedAt: fakeCreatedAt},
		{ExternalID: "3", Number: 3, Title: "C", State: "merged", BaseBranch: "main", HeadBranch: "feature/c", BaseSHA: "1111111111111111", HeadSHA: "4444444444444444",
			MergeCommit: "5555555555555555555555555555555555555555", MergedAt: fakeClosedAt, CreatedAt: fakeCreatedAt},
	}
	return a
}

// TestImport_oneEditForEachItem: one run of the import writes at most one edit of each item, for a new closed sub-issue with a link, a closed milestone, a merged and a stacked pull request, and two --update runs; the second, with no forge change, writes none.
func TestImport_oneEditForEachItem(t *testing.T) {
	opts := newRunOptions(t)
	a := stackedPlan()
	stats, _, err := Run(a, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(stats.Errors) != 0 {
		t.Fatalf("Errors = %+v", stats.Errors)
	}
	check := func(when string, before map[string]map[string]int) map[string]map[string]int {
		t.Helper()
		now := map[string]map[string]int{}
		for _, branch := range []string{"gitmsg/pm", "gitmsg/review"} {
			now[branch] = editCounts(t, opts.Workspace.Dir, branch)
			for hash, n := range now[branch] {
				if n-before[branch][hash] > 1 {
					t.Errorf("%s: the item %s on %s has %d edits from one run, want at most 1", when, hash, branch, n-before[branch][hash])
				}
			}
		}
		return now
	}
	first := check("first import", map[string]map[string]int{})
	if n := first["gitmsg/pm"][mappedHash(t, opts, "issue", "2")]; n != 1 {
		t.Errorf("the closed sub-issue has %d edits, want 1", n)
	}
	if n := first["gitmsg/pm"][mappedHash(t, opts, "milestone", "v1")]; n != 1 {
		t.Errorf("the closed milestone has %d edits, want 1", n)
	}
	if n := first["gitmsg/review"][mappedHash(t, opts, "pr", "3")]; n != 1 {
		t.Errorf("the merged pull request has %d edits, want 1", n)
	}
	a.pmPlan.Issues[1].Title = "Child renamed"
	a.revPlan.PRs[1].Title = "B renamed"
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	second := check("--update", first)
	if n := second["gitmsg/review"][mappedHash(t, opts, "pr", "2")] - first["gitmsg/review"][mappedHash(t, opts, "pr", "2")]; n != 1 {
		t.Errorf("the renamed stacked pull request has %d edits from --update, want 1", n)
	}
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("second update Run() error = %v", err)
	}
	third := check("--update with no change", second)
	for _, branch := range []string{"gitmsg/pm", "gitmsg/review"} {
		for hash, n := range third[branch] {
			if n != second[branch][hash] {
				t.Errorf("an --update with no forge change wrote an edit of %s on %s", hash, branch)
			}
		}
	}
}

// TestImportUpdate_carriesEachField: an --update edit carries each field that the forge did not change, read through the readers of pm and review: the links, the parent, the milestone, the labels, the assignees, a local due date and sprint, the reviewers, a local closes and the stack; it takes a draft flag that the forge changed.
func TestImportUpdate_carriesEachField(t *testing.T) {
	opts := newRunOptions(t)
	a := stackedPlan()
	a.pmPlan.Issues[1].State, a.pmPlan.Issues[1].ClosedAt = "open", time.Time{}
	a.pmPlan.Issues[1].Assignees = []string{"dev@example.com"}
	a.pmPlan.Issues = append(a.pmPlan.Issues, ImportIssue{ExternalID: "3", Number: 3, Title: "Related", State: "open", CreatedAt: fakeCreatedAt})
	a.pmPlan.Issues[1].RelatedIDs = []string{"3"}
	a.revPlan.PRs[1].Reviewers = []string{"rev@example.com"}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	childRef, stackedRef := itemRef(mappedHash(t, opts, "issue", "2")), itemRef(mappedHash(t, opts, "pr", "2"))
	sprint := pm.CreateSprint(opts.Workspace, "Sprint 1", "", pm.CreateSprintOptions{Start: fakeCreatedAt, End: fakeClosedAt})
	if !sprint.Success {
		t.Fatalf("CreateSprint() = %+v", sprint.Error)
	}
	due, sprintRef, closes := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), sprint.Data.ID, []string{itemRef(mappedHash(t, opts, "issue", "3"))}
	if r := pm.UpdateIssue(opts.Workspace, childRef, pm.UpdateIssueOptions{Due: &due, Sprint: &sprintRef}); !r.Success {
		t.Fatalf("local edit of the issue: %+v", r.Error)
	}
	if r := review.UpdatePR(opts.Workspace, stackedRef, review.UpdatePROptions{Closes: &closes}); !r.Success {
		t.Fatalf("local edit of the pull request: %+v", r.Error)
	}
	a.pmPlan.Issues[1].Title = "Child renamed"
	a.revPlan.PRs[1].Title = "B renamed"
	a.revPlan.PRs[0].IsDraft = true
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if stats.UpdatedIssues != 1 || stats.UpdatedPRs != 2 {
		t.Errorf("UpdatedIssues = %d, UpdatedPRs = %d, want 1 and 2", stats.UpdatedIssues, stats.UpdatedPRs)
	}
	hashOf := func(kind, id string) string { return mappedHash(t, opts, kind, id) }
	issue := pm.GetIssue(opts.Workspace, childRef)
	if !issue.Success || issue.Data.Subject != "Child renamed" {
		t.Fatalf("issue = %+v, want the renamed issue", issue)
	}
	got := issue.Data
	refHash := func(r *protocol.ResolvedRef) string {
		if r == nil {
			return ""
		}
		return shortSHA(r.Hash)
	}
	linkHashes := func(refs []protocol.ResolvedRef) string {
		out := make([]string, 0, len(refs))
		for _, r := range refs {
			out = append(out, shortSHA(r.Hash))
		}
		return strings.Join(out, ",")
	}
	for name, pair := range map[string][2]string{
		"root":      {refHash(got.Root), hashOf("issue", "1")},
		"milestone": {refHash(got.Milestone), hashOf("milestone", "v1")},
		"sprint":    {refHash(got.Sprint), shortSHA(protocol.ParseRef(sprint.Data.ID).Value)},
		"blocks":    {linkHashes(got.Blocks), hashOf("issue", "1")},
		"related":   {linkHashes(got.Related), hashOf("issue", "3")},
	} {
		if pair[0] != pair[1] {
			t.Errorf("issue %s = %q, want %q", name, pair[0], pair[1])
		}
	}
	if got.Parent != nil {
		t.Errorf("issue parent = %+v, want the first-level child to name its parent as root", got.Parent)
	}
	if got.State != pm.StateOpen || len(got.Labels) != 1 || got.Labels[0].Value != "bug" || strings.Join(got.Assignees, ",") != "dev@example.com" {
		t.Errorf("issue state = %q, labels = %+v, assignees = %v, want open, bug and dev@example.com", got.State, got.Labels, got.Assignees)
	}
	if got.Due == nil || !got.Due.Equal(due) {
		t.Errorf("issue due = %v, want the local due %v", got.Due, due)
	}
	stacked := review.GetPR(opts.Workspace, stackedRef)
	if !stacked.Success || stacked.Data.Subject != "B renamed" || !stacked.Data.IsDraft || strings.Join(stacked.Data.Reviewers, ",") != "rev@example.com" {
		t.Errorf("stacked pull request = %+v, want the new title, the draft flag and the reviewer", stacked.Data)
	}
	if len(stacked.Data.DependsOn) != 1 || protocol.ParseRef(stacked.Data.DependsOn[0]).Value != hashOf("pr", "1") {
		t.Errorf("stacked pull request depends-on = %v, want pull request 1", stacked.Data.DependsOn)
	}
	if len(stacked.Data.Closes) != 1 || protocol.ParseRef(stacked.Data.Closes[0]).Value != hashOf("issue", "3") {
		t.Errorf("stacked pull request closes = %v, want the local closes", stacked.Data.Closes)
	}
	if pr := review.GetPR(opts.Workspace, itemRef(hashOf("pr", "1"))); !pr.Success || !pr.Data.IsDraft {
		t.Errorf("pull request 1 = %+v, want the draft flag that the forge set", pr.Data)
	}
}

// authorTimes returns the git author time of each commit of the import on the extension branches.
func authorTimes(t *testing.T, dir string) map[string]time.Time {
	t.Helper()
	out := map[string]time.Time{}
	for _, branch := range []string{"gitmsg/pm", "gitmsg/review", "gitmsg/release", "gitmsg/social"} {
		for _, c := range branchCommits(t, dir, branch) {
			out[c.Hash] = c.Timestamp
		}
	}
	return out
}

// cacheStamps returns the timestamp of each core_commits row of a repository, keyed by hash.
func cacheStamps(t *testing.T, repoURL protocol.RepoID) map[string]string {
	t.Helper()
	stamps, err := cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		rows, err := db.Query(`SELECT hash, timestamp FROM core_commits WHERE repo_url = ? AND is_virtual = 0`, repoURL)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var hash, stamp string
			if err := rows.Scan(&hash, &stamp); err != nil {
				return nil, err
			}
			out[hash] = stamp
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the stamps: %v", err)
	}
	return stamps
}

// TestImport_cacheTimeIsTheAuthorTime: the cache time of each imported commit, a first version, a state edit and an --update edit, is the author time of its git commit, the author time of a first version is its forge time, and a reader shows the forge time of origin-time.
func TestImport_cacheTimeIsTheAuthorTime(t *testing.T) {
	opts := newRunOptions(t)
	a := newFakeAdapter()
	a.pmPlan.Milestones[0].State = "closed"
	a.revPlan.PRs[0].State, a.revPlan.PRs[0].ClosedAt = "closed", fakeClosedAt
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.pmPlan.Issues[1].Title += " (new)"
	a.revPlan.PRs[0].Title += " (new)"
	a.relPlan.Releases[0].Body += " (new)"
	a.socPlan.Posts[0].Content += " (new)"
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	stamps := cacheStamps(t, opts.Workspace.RepoURL)
	times := authorTimes(t, opts.Workspace.Dir)
	if len(times) == 0 {
		t.Fatal("no imported commit")
	}
	for hash, authored := range times {
		if got, want := stamps[hash], authored.UTC().Format(time.RFC3339); got != want {
			t.Errorf("cache time of %s = %q, want the author time %q", hash, got, want)
		}
	}
	if first := times[mappedHash(t, opts, "issue", "2")]; !first.Equal(fakeCreatedAt) {
		t.Errorf("author time of the first version of issue 2 = %v, want the forge time %v", first, fakeCreatedAt)
	}
	issue := pm.GetIssue(opts.Workspace, "#commit:"+mappedHash(t, opts, "issue", "2"))
	if !issue.Success || !issue.Data.Timestamp.Equal(fakeCreatedAt) {
		t.Errorf("issue time = %v, want the forge time %v", issue.Data.Timestamp, fakeCreatedAt)
	}
	pr := review.GetPRDetail(opts.Workspace, "#commit:"+mappedHash(t, opts, "pr", "7"))
	if !pr.Success || !pr.Data.Timestamp.Equal(fakeCreatedAt) || !pr.Data.ClosedAt.Equal(fakeClosedAt) {
		t.Errorf("pull request time = %v, closed %v, want the forge times", pr.Data.Timestamp, pr.Data.ClosedAt)
	}
	rel := releasepkg.GetReleases(opts.Workspace, opts.Workspace.RepoURL, "", "", 0)
	if !rel.Success || len(rel.Data) != 1 || !rel.Data[0].Timestamp.Equal(fakeCreatedAt) {
		t.Errorf("releases = %+v, want one with the forge time", rel.Data)
	}
}

// itemRows returns the rows of the pm, review and release tables and the resolved state of each commit of a repository, keyed by table and hash.
func itemRows(t *testing.T, repoURL protocol.RepoID) map[string]string {
	t.Helper()
	queries := map[string]string{
		"core_commits":  `SELECT hash, timestamp || '|' || COALESCE(origin_time, '') || '|' || COALESCE(resolved_message, '') || '|' || is_edit_commit || '|' || COALESCE(action, '') || '|' || is_retracted FROM core_commits WHERE repo_url = ? AND is_virtual = 0 AND branch LIKE 'gitmsg/%'`,
		"pm_items":      `SELECT hash, COALESCE(type, '') || '|' || COALESCE(state, '') || '|' || COALESCE(assignees, '') || '|' || COALESCE(milestone_hash, '') || '|' || COALESCE(parent_hash, '') || '|' || COALESCE(root_hash, '') FROM pm_items WHERE repo_url = ?`,
		"review_items":  `SELECT hash, COALESCE(type, '') || '|' || COALESCE(state, '') || '|' || draft || '|' || COALESCE(base, '') || '|' || COALESCE(head_tip, '') || '|' || COALESCE(depends_on, '') || '|' || COALESCE(reviewers, '') FROM review_items WHERE repo_url = ?`,
		"release_items": `SELECT hash, COALESCE(tag, '') || '|' || COALESCE(version, '') || '|' || COALESCE(artifacts, '') FROM release_items WHERE repo_url = ?`,
	}
	out := map[string]string{}
	for table, query := range queries {
		rows, err := cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
			rows, err := db.Query(query, repoURL)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			got := map[string]string{}
			for rows.Next() {
				var hash, value string
				if err := rows.Scan(&hash, &value); err != nil {
					return nil, err
				}
				got[table+" "+hash] = value
			}
			return got, rows.Err()
		})
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		maps.Copy(out, rows)
	}
	return out
}

// withRebuiltCache runs read against a new cache that a workspace sync builds from the commits, then opens the cache of the package again.
func withRebuiltCache(t *testing.T, ws gitmsg.Workspace, read func()) {
	t.Helper()
	cache.Reset()
	defer func() {
		cache.Reset()
		if err := cache.Open(runCacheDir); err != nil {
			t.Fatalf("open the cache of the package again: %v", err)
		}
	}()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("open a new cache: %v", err)
	}
	if _, err := fetch.SyncWorkspaceLocal(ws, []fetch.WorkspaceSyncFunc{pm.SyncWorkspaceBatch, review.SyncWorkspaceBatch, releasepkg.SyncWorkspaceBatch}); err != nil {
		t.Fatalf("sync the workspace: %v", err)
	}
	read()
}

// TestImportUpdate_closedItemShowsTheUpdate: after --update of 12 closed issues and 12 closed pull requests, the cache list, the history and a cache built again from the commits show the new version, and the rebuilt rows equal the rows of the import.
func TestImportUpdate_closedItemShowsTheUpdate(t *testing.T) {
	opts := newRunOptions(t)
	a := emptyPlans()
	for i := 1; i <= 12; i++ {
		a.pmPlan.Issues = append(a.pmPlan.Issues, ImportIssue{ExternalID: fmt.Sprint(i), Number: i, Title: fmt.Sprintf("Old title %d", i),
			State: "closed", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt})
		a.revPlan.PRs = append(a.revPlan.PRs, ImportPR{ExternalID: fmt.Sprint(i), Number: i, Title: fmt.Sprintf("Old title %d", i), State: "closed",
			BaseBranch: "main", HeadBranch: fmt.Sprintf("feature/%d", i), BaseSHA: "1111111111111111", HeadSHA: "2222222222222222",
			CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt})
	}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for i := range a.pmPlan.Issues {
		a.pmPlan.Issues[i].Title = fmt.Sprintf("New title %d", i+1)
		a.revPlan.PRs[i].Title = fmt.Sprintf("New title %d", i+1)
	}
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if stats.UpdatedIssues != 12 || stats.UpdatedPRs != 12 {
		t.Errorf("UpdatedIssues = %d, UpdatedPRs = %d, want 12 and 12", stats.UpdatedIssues, stats.UpdatedPRs)
	}
	repoURL := opts.Workspace.RepoURL
	showsNew := func(reader string) {
		t.Helper()
		for i := 1; i <= 12; i++ {
			want := fmt.Sprintf("New title %d", i)
			issueRef := "#commit:" + mappedHash(t, opts, "issue", fmt.Sprint(i))
			if is := pm.GetIssue(opts.Workspace, issueRef); !is.Success || is.Data.Subject != want || is.Data.State != pm.StateClosed {
				t.Errorf("%s: issue %d = %q %q, want %q closed", reader, i, is.Data.Subject, is.Data.State, want)
			}
			if pr := review.GetPR(opts.Workspace, "#commit:"+mappedHash(t, opts, "pr", fmt.Sprint(i))); !pr.Success || pr.Data.Subject != want || pr.Data.State != review.PRStateClosed {
				t.Errorf("%s: pull request %d = %q %q, want %q closed", reader, i, pr.Data.Subject, pr.Data.State, want)
			}
			history, err := gitmsg.GetHistory(protocol.CreateRef(protocol.RefTypeCommit, mappedHash(t, opts, "issue", fmt.Sprint(i)), repoURL, ""), repoURL)
			if err != nil || len(history) == 0 || !strings.HasPrefix(history[0].Content, want) {
				t.Errorf("%s: the history of issue %d starts with %+v, want %q", reader, i, history, want)
			}
		}
		issues := pm.GetIssues(gitmsg.Workspace{}, repoURL, "gitmsg/pm", nil, "", 100)
		for _, is := range issues.Data {
			if !strings.HasPrefix(is.Subject, "New title") {
				t.Errorf("%s: the issue list shows %q", reader, is.Subject)
			}
		}
	}
	showsNew("the cache of the import")
	imported := itemRows(t, repoURL)
	withRebuiltCache(t, opts.Workspace, func() {
		showsNew("a cache built again")
		rebuilt := itemRows(t, repoURL)
		for key, value := range imported {
			if rebuilt[key] != value {
				t.Errorf("row %s: import %q, rebuilt %q", key, value, rebuilt[key])
			}
		}
		for key := range rebuilt {
			if _, ok := imported[key]; !ok {
				t.Errorf("row %s is only in the rebuilt cache", key)
			}
		}
	})
}

// TestImport_authorTimeIsTheForgeTime: the author time of a first version is its forge creation time, of a close or merge edit the forge time of that event, and the time of the run when the forge gives none.
func TestImport_authorTimeIsTheForgeTime(t *testing.T) {
	opts := newRunOptions(t)
	merged := time.Date(2024, 8, 2, 10, 0, 0, 0, time.UTC)
	a := newFakeAdapter()
	a.pmPlan.Milestones[0].State = "closed"
	a.revPlan.PRs = append(a.revPlan.PRs, ImportPR{ExternalID: "8", Number: 8, Title: "Merged", State: "merged", BaseBranch: "main", HeadBranch: "feature/m",
		BaseSHA: "1111111111111111", HeadSHA: "2222222222222222", MergeCommit: "5555555555555555555555555555555555555555", MergedAt: merged, CreatedAt: fakeCreatedAt})
	a.pmPlan.Issues = append(a.pmPlan.Issues, ImportIssue{ExternalID: "3", Number: 3, Title: "No forge time", State: "open"})
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	run := opts.Workspace.Now.UTC().Truncate(time.Second)
	times := authorTimes(t, opts.Workspace.Dir)
	edits := func(branch, hash string) []time.Time {
		var out []time.Time
		for _, c := range branchCommits(t, opts.Workspace.Dir, branch) {
			if msg := protocol.ParseMessage(c.Message); msg != nil && strings.HasPrefix(protocol.ParseRef(msg.Header.Fields["edits"]).Value, hash) {
				out = append(out, c.Timestamp)
			}
		}
		return out
	}
	for name, pair := range map[string][2]time.Time{
		"the first version of an issue":  {times[mappedHash(t, opts, "issue", "1")], fakeCreatedAt},
		"the first version of a release": {times[mappedHash(t, opts, "release", "v1.0.0")], fakeCreatedAt},
		"the first version of a post":    {times[mappedHash(t, opts, "post", "9")], fakeCreatedAt},
		"an item with no forge time":     {times[mappedHash(t, opts, "issue", "3")], run},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Errorf("author time of %s = %v, want %v", name, pair[0], pair[1])
		}
	}
	for name, c := range map[string]struct {
		got  []time.Time
		want time.Time
	}{
		"the close of an issue":             {edits("gitmsg/pm", mappedHash(t, opts, "issue", "2")), fakeClosedAt},
		"the merge of a pull request":       {edits("gitmsg/review", mappedHash(t, opts, "pr", "8")), merged},
		"the close of a milestone, no time": {edits("gitmsg/pm", mappedHash(t, opts, "milestone", "v1.0")), run},
	} {
		if len(c.got) != 1 || !c.got[0].Equal(c.want) {
			t.Errorf("author time of %s = %v, want %v", name, c.got, c.want)
		}
	}
}

// TestImport_noAuthorTimeInTheFuture: a batch of 300 items with no forge time has no author time after the time of the run, an edit at most one second after it, and a hand edit after the import is the version that a reader shows.
func TestImport_noAuthorTimeInTheFuture(t *testing.T) {
	opts := newRunOptions(t)
	a := emptyPlans()
	const n = 300
	for i := 1; i <= n; i++ {
		issue := ImportIssue{ExternalID: fmt.Sprint(i), Number: i, Title: fmt.Sprintf("T %d", i), State: "open"}
		if i == n {
			issue.State = "closed"
		}
		a.pmPlan.Issues = append(a.pmPlan.Issues, issue)
	}
	a.pmPlan.Comments = []ImportComment{{ExternalID: "c1", PostID: fmt.Sprint(n), Content: "a comment", AuthorName: "B", AuthorEmail: "b@example.com"}}
	if s, _, err := Run(a, opts); err != nil || len(s.Errors) > 0 {
		t.Fatalf("Run() error = %v, %+v", err, s.Errors)
	}
	run := opts.Workspace.Now.UTC().Truncate(time.Second)
	for _, branch := range []string{"gitmsg/pm", "gitmsg/social"} {
		for _, c := range branchCommits(t, opts.Workspace.Dir, branch) {
			limit := run
			if msg := protocol.ParseMessage(c.Message); msg != nil && msg.Header.Fields["edits"] != "" {
				limit = run.Add(time.Second)
			}
			if c.Timestamp.After(limit) {
				t.Errorf("commit %s on %s has the author time %v, after %v", c.Hash, branch, c.Timestamp, limit)
			}
		}
	}
	if meta, err := cache.GetRepositoryFetchMeta(opts.Workspace.RepoURL); err != nil || meta.NewestCommitTime.After(run.Add(time.Second)) {
		t.Errorf("the newest cache time = %v, %v, want at most %v", meta.NewestCommitTime, err, run.Add(time.Second))
	}
	title := "Edited by hand"
	ref := itemRef(mappedHash(t, opts, "issue", fmt.Sprint(n-1)))
	if r := pm.UpdateIssue(gitmsg.ReadWorkspace(opts.Workspace.Dir), ref, pm.UpdateIssueOptions{Subject: &title}); !r.Success {
		t.Fatalf("hand edit: %+v", r.Error)
	}
	if issue := pm.GetIssue(opts.Workspace, ref); issue.Data.Subject != title {
		t.Errorf("issue after the hand edit = %q, want %q", issue.Data.Subject, title)
	}
}

// TestImportUpdate_mergedWithNoRecordIsTriedAgain: a merged pull request with no merge record stays open with one error, its forge time is not stored, and each --update tries the merge again, also when another field changed, until the merge record is there.
func TestImportUpdate_mergedWithNoRecordIsTriedAgain(t *testing.T) {
	opts := newRunOptions(t)
	avatarGit(t, opts.Workspace.Dir, "Forge", "forge@example.com", "commit", "-q", "--allow-empty", "-m", "base")
	avatarGit(t, opts.Workspace.Dir, "Forge", "forge@example.com", "commit", "-q", "--allow-empty", "-m", "merge")
	sha, err := git.ExecGit(opts.Workspace.Dir, []string{"rev-parse", "HEAD"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	a := emptyPlans()
	a.revPlan.PRs = []ImportPR{{ExternalID: "1", Number: 1, Title: "No merge commit", State: "merged", BaseBranch: "main", HeadBranch: "f1",
		BaseSHA: "1111111111111111", HeadSHA: "2222222222222222", MergedAt: fakeClosedAt, CreatedAt: fakeCreatedAt, UpdatedAt: fakeClosedAt}}
	check := func(when string, stats Stats, wantState review.PRState, wantError bool) {
		t.Helper()
		pr := review.GetPR(opts.Workspace, itemRef(mappedHash(t, opts, "pr", "1")))
		if !pr.Success || pr.Data.State != wantState {
			t.Errorf("%s: state = %q, want %q", when, pr.Data.State, wantState)
		}
		errs := make([]string, 0, len(stats.Errors))
		for _, e := range stats.Errors {
			errs = append(errs, e.Message)
		}
		if gotError := len(errs) == 1 && strings.Contains(errs[0], "it stays open"); gotError != wantError {
			t.Errorf("%s: errors = %q, want an error: %v", when, errs, wantError)
		}
		stored := ""
		if m, err := readMappingFile(opts.CacheDir, opts.RepoURL, ""); err == nil {
			stored = m.GetUpdatedAt(MappingKey("github", "pr", "1"))
		}
		if (stored != "") != (wantState == review.PRStateMerged) {
			t.Errorf("%s: stored updated_at = %q", when, stored)
		}
	}
	stats, _, err := Run(a, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	check("first import", stats, review.PRStateOpen, true)
	stats, _, _ = Run(a, nextRun(opts))
	check("--update with no change", stats, review.PRStateOpen, true)
	a.revPlan.PRs[0].Title = "Renamed"
	stats, _, _ = Run(a, nextRun(opts))
	check("--update with a new title", stats, review.PRStateOpen, true)
	if pr := review.GetPR(opts.Workspace, itemRef(mappedHash(t, opts, "pr", "1"))); pr.Data.Subject != "Renamed" {
		t.Errorf("the title = %q, want the new title", pr.Data.Subject)
	}
	a.revPlan.PRs[0].MergeCommit = sha.Stdout
	stats, _, _ = Run(a, nextRun(opts))
	check("--update with the merge record", stats, review.PRStateMerged, false)
}

// TestImportUpdate_dryRunWritesNothing: a dry run of an --update of a pull request that the forge merged counts it, and starts no git command that writes: no fetch of the merge commit, no ref and no commit.
func TestImportUpdate_dryRunWritesNothing(t *testing.T) {
	opts := newRunOptions(t)
	source := t.TempDir()
	avatarGit(t, source, "Source", "source@example.com", "init", "-q", "-b", "main")
	avatarGit(t, source, "Source", "source@example.com", "commit", "-q", "--allow-empty", "-m", "base")
	avatarGit(t, source, "Source", "source@example.com", "commit", "-q", "--allow-empty", "-m", "merge")
	sha, err := git.ExecGit(source, []string{"rev-parse", "HEAD"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	a := emptyPlans()
	a.revPlan.PRs = []ImportPR{{ExternalID: "1", Number: 1, Title: "P", State: "open", BaseBranch: "main", HeadBranch: "f1", BaseSHA: "1111111111111111", HeadSHA: "2222222222222222", CreatedAt: fakeCreatedAt}}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.revPlan.PRs[0].State, a.revPlan.PRs[0].MergeCommit, a.revPlan.PRs[0].MergedAt = "merged", sha.Stdout, fakeClosedAt
	a.revPlan.PRs[0].Title = "P renamed"
	dry := nextRun(opts)
	dry.DryRun, dry.Address = true, protocol.Address(source)
	var writes []string
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		switch args[0] {
		case "fetch", "update-ref", "commit-tree", "fast-import", "hash-object", "mktree", "tag", "push":
			writes = append(writes, strings.Join(args, " "))
		}
		return git.DefaultExec(ctx, dir, args)
	})
	stats, _, err := Run(a, dry)
	restore()
	if err != nil {
		t.Fatalf("dry Run() error = %v", err)
	}
	if stats.UpdatedPRs != 1 || len(stats.Errors) != 0 {
		t.Errorf("UpdatedPRs = %d, errors = %+v, want 1 and none", stats.UpdatedPRs, stats.Errors)
	}
	if len(writes) > 0 {
		t.Errorf("the dry run started git commands that write: %q", writes)
	}
	if git.CommitExists(opts.Workspace.Dir, sha.Stdout) {
		t.Error("the dry run fetched the merge commit")
	}
}

// TestImportUpdate_takesTheRemovedAndTheNewFields: an --update clears a due date of a milestone that the forge removed, and takes the checksums, the signer and the SBOM of a release that the forge changed.
func TestImportUpdate_takesTheRemovedAndTheNewFields(t *testing.T) {
	opts := newRunOptions(t)
	due := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	a := newFakeAdapter()
	a.pmPlan.Milestones[0].DueDate = &due
	a.relPlan.Releases[0].Checksums = "SHA256SUMS"
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.pmPlan.Milestones[0].DueDate = nil
	a.relPlan.Releases[0].Checksums, a.relPlan.Releases[0].SignedBy, a.relPlan.Releases[0].SBOM = "SHA512SUMS", "ABCD1234", "sbom.json"
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if stats.UpdatedMilestones != 1 || stats.UpdatedReleases != 1 {
		t.Errorf("UpdatedMilestones = %d, UpdatedReleases = %d, want 1 and 1", stats.UpdatedMilestones, stats.UpdatedReleases)
	}
	if m := pm.GetMilestone(opts.Workspace, itemRef(mappedHash(t, opts, "milestone", "v1.0"))); !m.Success || m.Data.Due != nil {
		t.Errorf("milestone due = %v, want none", m.Data.Due)
	}
	rel := releasepkg.GetReleases(opts.Workspace, opts.Workspace.RepoURL, "", "", 0)
	if !rel.Success || len(rel.Data) != 1 || rel.Data[0].Checksums != "SHA512SUMS" || rel.Data[0].SignedBy != "ABCD1234" || rel.Data[0].SBOM != "sbom.json" {
		t.Errorf("release = %+v, want the fields of the forge", rel.Data)
	}
}

// TestImport_noUpdatedAtForAZeroTime: an item whose forge gives no update time has no stored update time after an import and an --update.
func TestImport_noUpdatedAtForAZeroTime(t *testing.T) {
	opts := newRunOptions(t)
	a := newFakeAdapter()
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	m, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	for _, k := range [][2]string{{"issue", "1"}, {"milestone", "v1.0"}, {"pr", "7"}, {"release", "v1.0.0"}, {"post", "9"}} {
		if got := m.GetUpdatedAt(MappingKey("github", k[0], k[1])); got != "" {
			t.Errorf("stored updated_at of %s %s = %q, want none", k[0], k[1], got)
		}
	}
}

// TestImportUpdate_refusedParentKeepsTheClose: when the writer refuses the parent of an edit, the import writes the edit again with no parent, so the close of the issue is kept.
func TestImportUpdate_refusedParentKeepsTheClose(t *testing.T) {
	opts := newRunOptions(t)
	a := emptyPlans()
	a.pmPlan.Issues = []ImportIssue{
		{ExternalID: "1", Number: 1, Title: "One", State: "open", CreatedAt: fakeCreatedAt},
		{ExternalID: "2", Number: 2, Title: "Two", State: "open", ParentID: "1", CreatedAt: fakeCreatedAt},
	}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.pmPlan.Issues[0].ParentID, a.pmPlan.Issues[0].State, a.pmPlan.Issues[0].ClosedAt = "2", "closed", fakeClosedAt
	a.pmPlan.Issues[1].ParentID = ""
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if issue := pm.GetIssue(opts.Workspace, itemRef(mappedHash(t, opts, "issue", "1"))); issue.Data.State != pm.StateClosed || issue.Data.Parent != nil {
		t.Errorf("issue 1 state = %q, parent = %+v, want closed with no parent", issue.Data.State, issue.Data.Parent)
	}
	if len(stats.Errors) != 1 || stats.Errors[0].Type != "issue-parent" {
		t.Errorf("errors = %+v, want one refused parent", stats.Errors)
	}
}

// TestImportUpdate_blankTitleKeepsTheSubject: an --update whose forge title of a milestone, an issue, a pull request or a release is empty or only space characters keeps the stored subject, writes the other changes of the forge with no error, and a second run with no change writes no edit.
func TestImportUpdate_blankTitleKeepsTheSubject(t *testing.T) {
	opts := newRunOptions(t)
	a := newFakeAdapter()
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.pmPlan.Milestones[0].Title, a.pmPlan.Issues[0].Title, a.revPlan.PRs[0].Title, a.relPlan.Releases[0].Name = "", " ", "\t", ""
	a.pmPlan.Milestones[0].Body, a.revPlan.PRs[0].Body, a.relPlan.Releases[0].Body = "New milestone body", "New PR body", "New notes"
	a.pmPlan.Issues[0].State, a.pmPlan.Issues[0].ClosedAt = "closed", fakeClosedAt
	stats, _, err := Run(a, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if len(stats.Errors) != 0 {
		t.Errorf("errors = %+v, want none", stats.Errors)
	}
	issue := pm.GetIssue(opts.Workspace, itemRef(mappedHash(t, opts, "issue", "1")))
	if issue.Data.Subject != "First issue" || issue.Data.State != pm.StateClosed {
		t.Errorf("issue = %q %s, want the subject of the import, closed", issue.Data.Subject, issue.Data.State)
	}
	milestone := pm.GetMilestone(opts.Workspace, itemRef(mappedHash(t, opts, "milestone", "v1.0")))
	if milestone.Data.Subject != "v1.0" || milestone.Data.Body != "New milestone body" {
		t.Errorf("milestone = %q %q, want the title of the import and the new body", milestone.Data.Subject, milestone.Data.Body)
	}
	pr := review.GetPR(opts.Workspace, itemRef(mappedHash(t, opts, "pr", "7")))
	if pr.Data.Subject != "Add widget" || pr.Data.Body != "New PR body" {
		t.Errorf("pull request = %q %q, want the subject of the import and the new body", pr.Data.Subject, pr.Data.Body)
	}
	rel := releasepkg.GetReleases(opts.Workspace, opts.Workspace.RepoURL, "", "", 0)
	if !rel.Success || len(rel.Data) != 1 || rel.Data[0].Subject != "v1.0.0" || rel.Data[0].Body != "New notes" {
		t.Errorf("release = %+v, want the subject of the import and the new notes", rel.Data)
	}
	branches := []string{pm.PMBranch, review.ReviewBranch, releasepkg.ReleaseBranch}
	before := map[string]map[string]int{}
	for _, b := range branches {
		before[b] = editCounts(t, opts.Workspace.Dir, b)
	}
	if stats, _, err := Run(a, nextRun(opts)); err != nil || len(stats.Errors) != 0 {
		t.Fatalf("second update Run() = %+v, %v", stats.Errors, err)
	}
	for _, b := range branches {
		if after := editCounts(t, opts.Workspace.Dir, b); !maps.Equal(after, before[b]) {
			t.Errorf("second run with no change: edits on %s = %v, want %v", b, after, before[b])
		}
	}
}
