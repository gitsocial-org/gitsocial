// ingest_test.go - Tests of the cache rows of an import against a cache that a workspace sync builds again
package importpkg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// tablesWithNoRow names each table of the schema that has no row of a branch of the import in the comparison, with the reason.
var tablesWithNoRow = map[string]string{
	"core_fts":                      "the search index has no branch column; its rows have the row numbers of one cache",
	"core_fts_config":               "a table of the search index",
	"core_fts_data":                 "a table of the search index",
	"core_fts_docsize":              "a table of the search index",
	"core_fts_idx":                  "a table of the search index",
	"core_repositories":             "the row of the workspace has the branch *",
	"core_fetch_ranges":             "no branch column; the fetch of a repository that is not followed",
	"core_lists":                    "no branch column; the fixture has no list",
	"core_list_repositories":        "the fixture has no list",
	"core_notification_state":       "no branch column; nothing is sent or read",
	"core_edit_acceptances":         "the fixture has no proposal",
	"core_edit_declines":            "the fixture has no proposal",
	"core_trailer_refs":             "a GitMsg commit gives no trailer row, and each imported commit is one",
	"core_repository_meta":          "no branch column; the fake forge gives no metadata",
	"core_sync_tips":                "no branch column; the gate of the sync",
	"core_domain_documents":         "no branch column; an identity cache",
	"core_verified_bindings":        "no branch column; an identity cache",
	"core_forge_keys":               "no branch column; an identity cache",
	"core_signatures_waiting":       "no branch column; an identity cache",
	"core_merge_signers":            "no branch column; an identity cache",
	"core_forge_key_lookups":        "no branch column; an identity cache",
	"memo_items":                    "the import writes no memo",
	"release_sbom_cache":            "no branch column; a fetch of an SBOM fills it",
	"review_branch_observations":    "the tips of code branches, which a fetch writes",
	"social_followers":              "no branch column; the fixture has no follower",
	"social_repo_lists":             "no branch column; the fixture has no list",
	"social_repo_list_repositories": "the fixture has no list",
}

// branchColumns are the columns that hold the branch of a row, in the order that the comparison takes them.
var branchColumns = []string{"branch", "edit_branch", "from_branch"}

// tableRows returns the sorted rows of each table of the schema, each row with each column but fetched_at; with branches, only the rows of a table with a branch column whose branch is one of them, and the tables with no branch column apart; with none, each row of each table but the tables of the search index.
func tableRows(t *testing.T, branches []string) (map[string][]string, []string) {
	t.Helper()
	var noBranch []string
	out, err := cache.QueryLocked(func(db *sql.DB) (map[string][]string, error) {
		names, err := columnOf(db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if err != nil {
			return nil, err
		}
		out := map[string][]string{}
		for _, name := range names {
			columns, err := columnOf(db, `SELECT name FROM pragma_table_info(?) WHERE name != 'fetched_at'`, name)
			if err != nil {
				return nil, err
			}
			where := ""
			if branches != nil {
				branch := ""
				for _, c := range branchColumns {
					if slices.Contains(columns, c) {
						branch = c
						break
					}
				}
				if branch == "" {
					noBranch = append(noBranch, name)
					continue
				}
				where = " WHERE " + branch + " IN ('" + strings.Join(branches, "', '") + "')"
			} else if strings.HasPrefix(name, "core_fts") {
				continue
			}
			exprs := make([]string, len(columns))
			for i, c := range columns {
				exprs[i] = fmt.Sprintf("'%s=' || COALESCE(CAST(%s AS TEXT), 'NULL')", c, c)
			}
			rows, err := columnOf(db, "SELECT "+strings.Join(exprs, " || '|' || ")+" FROM "+name+where)
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", name, err)
			}
			slices.Sort(rows)
			out[name] = rows
		}
		return out, nil
	})
	if err != nil {
		t.Fatalf("read the cache rows: %v", err)
	}
	return out, noBranch
}

// columnOf returns the one text column of each row of a query.
func columnOf(db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// openCache makes the cache in dir the cache of the package.
func openCache(t *testing.T, dir string) {
	t.Helper()
	cache.Reset()
	if err := cache.Open(dir); err != nil {
		t.Fatalf("open the cache %s: %v", dir, err)
	}
}

// rowsOnlyIn returns the rows of a that b does not have, each row counted.
func rowsOnlyIn(a, b []string) []string {
	left := map[string]int{}
	for _, r := range b {
		left[r]++
	}
	var out []string
	for _, r := range a {
		if left[r] > 0 {
			left[r]--
			continue
		}
		out = append(out, r)
	}
	return out
}

// importBranches returns the branches of the items in the mapping of a run.
func importBranches(t *testing.T, opts Options) []string {
	t.Helper()
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	var out []string
	for _, item := range mapping.Items {
		if !slices.Contains(out, item.Branch) {
			out = append(out, item.Branch)
		}
	}
	slices.Sort(out)
	return out
}

// sameRows reports each table whose rows differ between a and b; with reasons, a table with no row in both must have a reason, and a table with a reason must have no row.
func sameRows(t *testing.T, when string, a, b map[string][]string, reasons map[string]string) {
	t.Helper()
	names := map[string]bool{}
	for name := range a {
		names[name] = true
	}
	for name := range b {
		names[name] = true
	}
	for name := range names {
		reason := reasons[name]
		if reasons != nil && len(a[name]) == 0 && len(b[name]) == 0 {
			if reason == "" {
				t.Errorf("%s: the table %s has no row in the comparison and no reason", when, name)
			}
			continue
		}
		if reason != "" {
			t.Errorf("%s: the table %s has rows, and its reason %q is not true", when, name, reason)
		}
		onlyA, onlyB := rowsOnlyIn(a[name], b[name]), rowsOnlyIn(b[name], a[name])
		if len(onlyA) > 0 || len(onlyB) > 0 {
			t.Errorf("%s: the table %s has %d rows only in the cache of the import and %d only in the rebuilt cache\nimport:  %q\nrebuilt: %q", when, name, len(onlyA), len(onlyB), onlyA, onlyB)
		}
	}
}

// compareWithRebuild compares the rows of the branches of the import in the cache of importDir with those of a new cache that the ingest of the workspace sync builds from the commits; then, after the full workspace sync of a command on a copy of the cache of the import, each row of each table with those of a new cache that the same full sync builds.
func compareWithRebuild(t *testing.T, when, importDir string, opts Options) {
	t.Helper()
	branches := importBranches(t, opts)
	imported, noBranch := tableRows(t, branches)
	openCache(t, t.TempDir())
	if _, err := fetch.SyncWorkspaceLocal(gitmsg.ReadWorkspace(opts.Workspace.Dir), client.WorkspaceSyncs()); err != nil {
		t.Fatalf("%s: sync the workspace: %v", when, err)
	}
	rebuilt, _ := tableRows(t, branches)
	openCache(t, t.TempDir())
	if _, err := client.SyncWorkspaceLocal(gitmsg.ReadWorkspace(opts.Workspace.Dir)); err != nil {
		t.Fatalf("%s: full sync of a new cache: %v", when, err)
	}
	fullRebuilt, _ := tableRows(t, nil)
	openCache(t, importDir)
	for _, name := range noBranch {
		if tablesWithNoRow[name] == "" {
			t.Errorf("%s: the table %s has no branch column and no reason", when, name)
		}
	}
	sameRows(t, when, imported, rebuilt, tablesWithNoRow)
	// The full sync runs on a copy, so the next run of the test continues on the cache of the import alone.
	cache.Reset()
	copyDir := t.TempDir()
	if err := os.CopyFS(copyDir, os.DirFS(importDir)); err != nil {
		t.Fatalf("%s: copy the cache of the import: %v", when, err)
	}
	openCache(t, copyDir)
	if _, err := client.SyncWorkspaceLocal(gitmsg.ReadWorkspace(opts.Workspace.Dir)); err != nil {
		t.Fatalf("%s: full sync of the cache of the import: %v", when, err)
	}
	full, _ := tableRows(t, nil)
	openCache(t, importDir)
	sameRows(t, when+" and a full sync", full, fullRebuilt, nil)
}

// richPlan returns an adapter with milestones, issues, releases, pull requests, posts and comments, each text with an @email mention, links of each kind, a parent, labels, assignees, reviewers, a due date, release artifacts, a draft, a stacked and a fork pull request, a closed issue and pull request, replies and an orphan reply.
func richPlan() *fakeAdapter {
	a := emptyPlans()
	due := time.Date(2024, 9, 1, 0, 0, 0, 0, time.UTC)
	a.pmPlan.Milestones = []ImportMilestone{
		{ExternalID: "m1", Number: 1, Title: "M1", Body: "For @amy@example.com", State: "closed", DueDate: &due, CreatedAt: fakeCreatedAt},
		{ExternalID: "m2", Number: 2, Title: "M2", Body: "Open one", State: "open", CreatedAt: fakeCreatedAt},
	}
	a.pmPlan.Issues = []ImportIssue{
		{ExternalID: "1", Number: 1, Title: "Parent", Body: "Ask @amy@example.com", State: "open", Labels: []string{"bug", "priority/high"}, Assignees: []string{"bob@example.com"},
			MilestoneID: "m1", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "2", Number: 2, Title: "Child", Body: "See @bob@example.com", State: "closed", ParentID: "1", BlocksIDs: []string{"1"}, RelatedIDs: []string{"3"},
			AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt, ClosedByName: "B", ClosedByEmail: "b@example.com"},
		{ExternalID: "3", Number: 3, Title: "Third", Body: "Plain", State: "open", BlockedByIDs: []string{"1"}, MilestoneID: "m2",
			AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt},
	}
	a.pmPlan.Comments = []ImportComment{
		{ExternalID: "100", PostID: "1", Content: "Me too @carol@example.com", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "101", PostID: "1", Content: "Ping @test@test.com", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt.Add(time.Hour)},
		{ExternalID: "102", PostID: "2", Content: "On the child", AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt},
	}
	a.relPlan.Releases = []ImportRelease{
		{ExternalID: "v1.0.0", Name: "v1.0.0", Body: "Thanks @amy@example.com", Tag: "v1.0.0", Version: "1.0.0", Artifacts: []string{"app-linux.tar.gz", "app-darwin.tar.gz"},
			ArtifactURL: "https://example.com/dl", Checksums: "SHA256SUMS", SBOM: "app.spdx.json", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "v1.1.0-rc1", Name: "rc", Body: "Pre", Tag: "v1.1.0-rc1", Version: "1.1.0-rc1", Prerelease: true, AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
	}
	a.revPlan.Forks = []string{"https://github.com/forker/widgets"}
	a.revPlan.PRs = []ImportPR{
		{ExternalID: "7", Number: 7, Title: "Add widget", Body: "Review @dan@example.com", State: "open", BaseBranch: "main", HeadBranch: "feature/w",
			BaseSHA: "1111111111111111", HeadSHA: "2222222222222222", Labels: []string{"enhancement"}, Reviewers: []string{"carol@example.com"},
			AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "8", Number: 8, Title: "Old widget", Body: "Closed for @amy@example.com", State: "closed", BaseBranch: "main", HeadBranch: "feature/o",
			BaseSHA: "1111111111111111", HeadSHA: "3333333333333333", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt},
		{ExternalID: "9", Number: 9, Title: "Stacked", Body: "On 7", State: "open", IsDraft: true, BaseBranch: "feature/w", HeadBranch: "feature/x",
			BaseSHA: "2222222222222222", HeadSHA: "4444444444444444", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "10", Number: 10, Title: "From a fork", Body: "Fork @amy@example.com", State: "open", BaseBranch: "main", HeadBranch: "patch-1", HeadRepo: "https://github.com/forker/widgets",
			BaseSHA: "1111111111111111", HeadSHA: "5555555555555555", AuthorName: "F", AuthorEmail: "f@example.com", CreatedAt: fakeCreatedAt},
	}
	a.revPlan.Comments = []ImportComment{
		{ExternalID: "200", PostID: "7", Content: "Looks good @amy@example.com", AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "201", PostID: "10", Content: "On the fork one", AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt},
	}
	a.socPlan.Posts = []ImportPost{
		{ExternalID: "9", Content: "Hello @amy@example.com", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "12", Content: "Second post", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
	}
	a.socPlan.Comments = []ImportComment{
		{ExternalID: "900", PostID: "9", Content: "Hi @bob@example.com", AuthorName: "B", AuthorEmail: "b@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "901", PostID: "9", ParentID: "900", Content: "Reply to @amy@example.com", AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "902", PostID: "9", ParentID: "901", Content: "Deep reply", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
		{ExternalID: "903", PostID: "12", ParentID: "nope", Content: "Orphan reply", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt},
	}
	return a
}

// TestImport_cacheEqualsARebuild: after an import and after an --update, the rows of each table of the schema for the branches of the import equal those of a cache that the ingest of the workspace sync builds again from the commits, fetched_at left out; after the full sync of a command, each row of each table equals that of a new cache that the same sync builds; also with a social branch of another name.
func TestImport_cacheEqualsARebuild(t *testing.T) {
	for _, socialBranch := range []string{"", "community"} {
		t.Run("social branch "+socialBranch, func(t *testing.T) {
			opts := newRunOptions(t)
			if socialBranch != "" {
				if err := gitmsg.SetExtConfigValue(opts.Workspace.Dir, "social", "branch", socialBranch); err != nil {
					t.Fatal(err)
				}
				opts.Workspace = gitmsg.ReadWorkspace(opts.Workspace.Dir)
			}
			importDir := t.TempDir()
			openCache(t, importDir)
			t.Cleanup(func() { openCache(t, runCacheDir) })
			a := richPlan()
			if s, _, err := Run(a, opts); err != nil || len(s.Errors) > 0 {
				t.Fatalf("Run() error = %v, %+v", err, s.Errors)
			}
			if socialBranch != "" && !slices.Contains(importBranches(t, opts), socialBranch) {
				t.Fatalf("the branches of the import %v have no %s", importBranches(t, opts), socialBranch)
			}
			compareWithRebuild(t, "the import", importDir, opts)
			a.pmPlan.Issues[0].Title += " (new)"
			a.pmPlan.Issues[2].State, a.pmPlan.Issues[2].ClosedAt = "closed", fakeClosedAt
			a.revPlan.PRs[0].Title += " (new)"
			a.revPlan.PRs[2].IsDraft = false
			a.relPlan.Releases[0].Body += " (new)"
			a.socPlan.Posts[0].Content += " (new)"
			if s, _, err := Run(a, nextRun(opts)); err != nil || len(s.Errors) > 0 {
				t.Fatalf("update Run() error = %v, %+v", err, s.Errors)
			}
			compareWithRebuild(t, "the --update", importDir, opts)
		})
	}
}

// TestImport_mentionGivesANotification: an @email mention in an imported issue gives one mention notification to that email on the cache of the import, an --update with no forge change adds none, and an edit of the text with the mention adds one, as a sync of the edit gives it.
func TestImport_mentionGivesANotification(t *testing.T) {
	opts := newRunOptions(t)
	a := emptyPlans()
	a.pmPlan.Issues = []ImportIssue{{ExternalID: "1", Number: 1, Title: "Ask", Body: "Ask @amy@example.com", State: "open", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt}}
	check := func(when string, want int) {
		t.Helper()
		ws := gitmsg.ReadWorkspace(opts.Workspace.Dir)
		ws.Email = "amy@example.com"
		got, err := notifications.GetAll(ws, notifications.Filter{Types: []string{"mention"}})
		if err != nil {
			t.Fatalf("%s: GetAll() error = %v", when, err)
		}
		if len(got) != want {
			t.Errorf("%s: mention notifications = %d, want %d", when, len(got), want)
		}
	}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	check("the import", 1)
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	check("an --update with no forge change", 1)
	a.pmPlan.Issues[0].Body += " again"
	if _, _, err := Run(a, nextRun(opts)); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	check("an --update that edits the text", 2)
}

// TestRun_refusesNoWorkspaceSyncs: a run that is no dry run and has no sync functions of the workspace sync gives an error and writes no commit; a dry run needs none.
func TestRun_refusesNoWorkspaceSyncs(t *testing.T) {
	opts := newRunOptions(t)
	opts.WorkspaceSyncs = nil
	if _, _, err := Run(newFakeAdapter(), opts); err == nil || !strings.Contains(err.Error(), "WorkspaceSyncs") {
		t.Errorf("Run() error = %v, want an error that names WorkspaceSyncs", err)
	}
	for _, branch := range []string{"gitmsg/pm", "gitmsg/release", "gitmsg/review", "gitmsg/social"} {
		if n := len(branchCommits(t, opts.Workspace.Dir, branch)); n != 0 {
			t.Errorf("the run wrote %d commits on %s", n, branch)
		}
	}
	opts.DryRun = true
	if _, _, err := Run(newFakeAdapter(), opts); err != nil {
		t.Errorf("dry Run() error = %v, want none", err)
	}
}

// hashArgs returns the count of the commits that a git log --no-walk reads.
func hashArgs(args []string) int {
	n := 0
	for _, a := range args[slices.Index(args, "--no-walk")+1:] {
		if strings.HasPrefix(a, "-") {
			break
		}
		n++
	}
	return n
}

// TestRun_rerunAfterAFailedIngestSkipsTheItems: when the read of the three new issues fails after their fast-import, the run gives an error, and a plain rerun does not import the issues again and lists them from the cache.
func TestRun_rerunAfterAFailedIngestSkipsTheItems(t *testing.T) {
	opts := newRunOptions(t)
	a := richPlan()
	var failed atomic.Bool
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if args[0] == "log" && slices.Contains(args, "--no-walk") && hashArgs(args) == len(a.pmPlan.Issues) && failed.CompareAndSwap(false, true) {
			return nil, errors.New("injected")
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	s, _, err := Run(a, opts)
	restore()
	if err != nil || !failed.Load() || len(s.Errors) == 0 {
		t.Fatalf("first Run() error = %v, errors = %+v, injected = %v, want an import error", err, s.Errors, failed.Load())
	}
	rerun := opts
	rerun.Workspace = gitmsg.ReadWorkspace(opts.Workspace.Dir)
	if _, _, err := Run(a, rerun); err != nil {
		t.Fatalf("rerun Run() error = %v", err)
	}
	firsts := 0
	for _, c := range branchCommits(t, opts.Workspace.Dir, pm.PMBranch) {
		if msg := protocol.ParseMessage(c.Message); msg != nil && msg.Header.Fields["type"] == "issue" && msg.Header.Fields["edits"] == "" {
			firsts++
		}
	}
	if firsts != len(a.pmPlan.Issues) {
		t.Errorf("first versions of issues = %d, want %d", firsts, len(a.pmPlan.Issues))
	}
	if issues := pm.GetIssues(opts.Workspace, opts.Workspace.RepoURL, pm.PMBranch, nil, "", 100); len(issues.Data) != len(a.pmPlan.Issues) {
		t.Errorf("issues in the cache = %d, want %d", len(issues.Data), len(a.pmPlan.Issues))
	}
}
