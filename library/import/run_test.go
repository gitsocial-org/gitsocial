// run_test.go - End-to-end tests for the import pipeline, driven by a fake adapter
package importpkg

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	releasepkg "github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var (
	runRepoTemplate string
	runCacheDir     string
)

// TestMain builds one repo template and one cache for the package.
func TestMain(m *testing.M) {
	dir, err := testutil.NewRepoTemplate()
	if err != nil {
		panic(err)
	}
	runRepoTemplate = dir
	cacheDir, err := os.MkdirTemp("", "import-test-cache-*")
	if err != nil {
		panic(err)
	}
	if err := cache.Open(cacheDir); err != nil {
		panic(err)
	}
	runCacheDir = cacheDir
	code := m.Run()
	cache.Reset()
	os.RemoveAll(cacheDir)
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeAdapter is a SourceAdapter serving canned plans, so Run needs no platform.
type fakeAdapter struct {
	counts    ItemCounts
	pmPlan    *PMPlan
	relPlan   *ReleasePlan
	revPlan   *ReviewPlan
	socPlan   *SocialPlan
	pmErr     error
	seenSkips map[string]bool
}

// Platform identifies the fake as a GitHub import for mapping keys and origin URLs.
func (a *fakeAdapter) Platform() string { return "github" }

// CountItems returns the canned totals.
func (a *fakeAdapter) CountItems(FetchOptions) (ItemCounts, error) { return a.counts, nil }

// FetchPM records the options Run passed and returns the canned PM plan.
func (a *fakeAdapter) FetchPM(opts FetchOptions) (*PMPlan, error) {
	a.seenSkips = opts.SkipExternalIDs
	if a.pmErr != nil {
		return nil, a.pmErr
	}
	return a.pmPlan, nil
}

// FetchReleases returns the canned release plan.
func (a *fakeAdapter) FetchReleases(FetchOptions) (*ReleasePlan, error) { return a.relPlan, nil }

// FetchReview returns the canned review plan.
func (a *fakeAdapter) FetchReview(FetchOptions) (*ReviewPlan, error) { return a.revPlan, nil }

// FetchSocial returns the canned social plan.
func (a *fakeAdapter) FetchSocial(FetchOptions) (*SocialPlan, error) { return a.socPlan, nil }

var (
	fakeCreatedAt = time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	fakeClosedAt  = time.Date(2024, 7, 1, 9, 30, 0, 0, time.UTC)
)

// newFakeAdapter builds an adapter carrying one item of every importable kind.
func newFakeAdapter() *fakeAdapter {
	return &fakeAdapter{
		counts: ItemCounts{Issues: 2, PRs: 1, Releases: 1, Discussions: 1},
		pmPlan: &PMPlan{
			Milestones: []ImportMilestone{{
				ExternalID: "v1.0", Number: 1, Title: "v1.0", Body: "First milestone",
				State: "open", AuthorName: "Alice", AuthorEmail: "alice@example.com",
				CreatedAt: fakeCreatedAt,
			}},
			Issues: []ImportIssue{
				{
					ExternalID: "1", Number: 1, Title: "First issue", Body: "Body one",
					State: "open", Labels: []string{"bug"}, Assignees: []string{"bob@example.com"},
					MilestoneID: "v1.0", AuthorName: "Alice", AuthorEmail: "alice@example.com",
					CreatedAt: fakeCreatedAt,
				},
				{
					ExternalID: "2", Number: 2, Title: "Second issue", Body: "Body two",
					State: "closed", AuthorName: "Bob", AuthorEmail: "bob@example.com",
					CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt,
					ClosedByName: "Alice", ClosedByEmail: "alice@example.com",
				},
			},
			Comments: []ImportComment{{
				ExternalID: "100", PostID: "1", Content: "Me too",
				AuthorName: "Bob", AuthorEmail: "bob@example.com", CreatedAt: fakeCreatedAt,
			}},
			Filtered: 3,
		},
		relPlan: &ReleasePlan{Releases: []ImportRelease{{
			ExternalID: "v1.0.0", Name: "v1.0.0", Body: "Release notes",
			Tag: "v1.0.0", Version: "1.0.0", AuthorName: "Alice",
			AuthorEmail: "alice@example.com", CreatedAt: fakeCreatedAt,
		}}},
		revPlan: &ReviewPlan{PRs: []ImportPR{{
			ExternalID: "7", Number: 7, Title: "Add widget", Body: "Adds a widget",
			State: "open", BaseBranch: "main", HeadBranch: "feature/widget",
			Labels: []string{"enhancement"}, Reviewers: []string{"carol@example.com"},
			AuthorName: "Bob", AuthorEmail: "bob@example.com", CreatedAt: fakeCreatedAt,
		}}},
		socPlan: &SocialPlan{
			Posts: []ImportPost{{
				ExternalID: "9", Content: "Hello world", AuthorName: "Alice",
				AuthorEmail: "alice@example.com", CreatedAt: fakeCreatedAt,
			}},
			Comments: []ImportComment{{
				ExternalID: "900", PostID: "9", Content: "Nice one",
				AuthorName: "Bob", AuthorEmail: "bob@example.com", CreatedAt: fakeCreatedAt,
			}},
		},
	}
}

// newRunOptions returns Options for a fresh workspace and mapping directory.
func newRunOptions(t *testing.T) Options {
	t.Helper()
	return Options{
		Workspace:      gitmsg.ReadWorkspace(testutil.CopyRepo(t, runRepoTemplate)),
		RepoURL:        "https://github.com/acme/widgets",
		CacheDir:       t.TempDir(),
		Extensions:     []string{"all"},
		WorkspaceSyncs: client.WorkspaceSyncs(),
	}
}

// branchCommits returns the commits on an extension branch, or nil when absent.
func branchCommits(t *testing.T, workdir, branch string) []git.Commit {
	t.Helper()
	commits, err := git.GetCommits(workdir, &git.GetCommitsOptions{Branch: branch})
	if err != nil {
		return nil
	}
	return commits
}

// findCommit returns the parsed commit on a branch whose content starts with prefix.
func findCommit(t *testing.T, workdir, branch, prefix string) *protocol.Message {
	t.Helper()
	for _, c := range branchCommits(t, workdir, branch) {
		msg := protocol.ParseMessage(c.Message)
		if msg != nil && len(msg.Content) >= len(prefix) && msg.Content[:len(prefix)] == prefix {
			return msg
		}
	}
	t.Fatalf("no commit on %s whose content starts with %q", branch, prefix)
	return nil
}

func TestRun_CreatesItems(t *testing.T) {
	opts := newRunOptions(t)
	var phases []string
	opts.OnProgress = func(e ProgressEvent) {
		if e.Phase == PhaseDone {
			phases = append(phases, e.Extension)
		}
	}
	adapter := newFakeAdapter()
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := Stats{Milestones: 1, Issues: 2, Releases: 1, PRs: 1, Posts: 1, Comments: 2, FilteredIssues: 3}
	if stats.Milestones != want.Milestones || stats.Issues != want.Issues ||
		stats.Releases != want.Releases || stats.PRs != want.PRs ||
		stats.Posts != want.Posts || stats.Comments != want.Comments {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
	if stats.FilteredIssues != want.FilteredIssues {
		t.Errorf("FilteredIssues = %d, want %d", stats.FilteredIssues, want.FilteredIssues)
	}
	if len(stats.Errors) != 0 {
		t.Errorf("Errors = %+v, want none", stats.Errors)
	}
	if fmt.Sprint(phases) != fmt.Sprint([]string{"pm", "release", "review", "social"}) {
		t.Errorf("done phases = %v", phases)
	}

	// Commits landed on the extension branches: 1 milestone + 2 issues + 1 close edit.
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/pm")); n != 4 {
		t.Errorf("gitmsg/pm commits = %d, want 4", n)
	}
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/release")); n != 1 {
		t.Errorf("gitmsg/release commits = %d, want 1", n)
	}
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/review")); n != 1 {
		t.Errorf("gitmsg/review commits = %d, want 1", n)
	}
	// 1 post + 1 discussion comment + 1 issue comment.
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/social")); n != 3 {
		t.Errorf("gitmsg/social commits = %d, want 3", n)
	}

	// The issue commit carries the GitMsg headers and upstream provenance.
	issueMsg := findCommit(t, opts.Workspace.Dir, "gitmsg/pm", "First issue")
	fields := issueMsg.Header.Fields
	for key, want := range map[string]string{
		"type": "issue", "state": "open", "labels": "kind/bug",
		"assignees": "bob@example.com", "origin-platform": "github",
		"origin-author-name": "Alice", "origin-author-email": "alice@example.com",
		"origin-url":  "https://github.com/acme/widgets/issues/1",
		"origin-time": "2024-06-15T12:00:00Z",
	} {
		if fields[key] != want {
			t.Errorf("issue header %s = %q, want %q", key, fields[key], want)
		}
	}
	if fields["milestone"] == "" {
		t.Error("issue header milestone is empty, want a ref to the imported milestone")
	}

	// The closed issue got a follow-up edit commit carrying state=closed.
	closeMsg := findCommit(t, opts.Workspace.Dir, "gitmsg/pm", "Second issue")
	var sawClose bool
	for _, c := range branchCommits(t, opts.Workspace.Dir, "gitmsg/pm") {
		msg := protocol.ParseMessage(c.Message)
		if msg != nil && msg.Header.Fields["edits"] != "" && msg.Header.Fields["state"] == "closed" {
			sawClose = true
		}
	}
	if !sawClose {
		t.Error("no edit commit with state=closed for the closed issue")
	}
	if closeMsg.Header.Fields["type"] != "issue" {
		t.Errorf("closed issue type = %q", closeMsg.Header.Fields["type"])
	}

	// The extensions read the imported items back.
	repoURL := gitmsg.ReadWorkspace(opts.Workspace.Dir).RepoURL
	issues := pm.GetIssues(gitmsg.Workspace{}, repoURL, "gitmsg/pm", nil, "", 100)
	if !issues.Success {
		t.Fatalf("GetIssues() failed: %s", issues.Error.Message)
	}
	if len(issues.Data) != 2 {
		t.Fatalf("GetIssues() returned %d issues, want 2", len(issues.Data))
	}
	bySubject := map[string]pm.Issue{}
	for _, issue := range issues.Data {
		bySubject[issue.Subject] = issue
	}
	first, ok := bySubject["First issue"]
	if !ok {
		t.Fatalf("issues = %v", bySubject)
	}
	if first.State != pm.StateOpen {
		t.Errorf("First issue State = %q, want open", first.State)
	}
	if first.Origin == nil || first.Origin.Platform != "github" || first.Origin.AuthorName != "Alice" {
		t.Errorf("First issue Origin = %+v", first.Origin)
	}
	if len(first.Labels) != 1 || first.Labels[0].Scope != "kind" || first.Labels[0].Value != "bug" {
		t.Errorf("First issue Labels = %+v", first.Labels)
	}
	if second := bySubject["Second issue"]; second.State != pm.StateClosed {
		t.Errorf("Second issue State = %q, want closed", second.State)
	}

	releases := releasepkg.GetReleases(gitmsg.Workspace{}, repoURL, "gitmsg/release", "", 100)
	if !releases.Success {
		t.Fatalf("GetReleases() failed: %s", releases.Error.Message)
	}
	if len(releases.Data) != 1 || releases.Data[0].Tag != "v1.0.0" {
		t.Errorf("releases = %+v", releases.Data)
	}

	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	for _, key := range []string{
		MappingKey("github", "milestone", "v1.0"),
		MappingKey("github", "issue", "1"),
		MappingKey("github", "issue", "2"),
		MappingKey("github", "issue-comment", "100"),
		MappingKey("github", "release", "v1.0.0"),
		MappingKey("github", "pr", "7"),
		MappingKey("github", "post", "9"),
		MappingKey("github", "comment", "900"),
	} {
		if !mapping.IsMapped(key) {
			t.Errorf("mapping is missing %s", key)
		}
	}
	if mapping.Source != "github" || mapping.RepoURL != opts.RepoURL {
		t.Errorf("mapping Source = %q, RepoURL = %q", mapping.Source, mapping.RepoURL)
	}

	prHash := mapping.GetHash(MappingKey("github", "pr", "7"))
	pr := review.GetPR(gitmsg.Workspace{}, protocol.CreateRef(protocol.RefTypeCommit, prHash, repoURL, ""))
	if !pr.Success {
		t.Fatalf("GetPR(gitmsg.Workspace{}, %s) failed: %s", prHash, pr.Error.Message)
	}
	if pr.Data.Subject != "Add widget" || pr.Data.State != "open" {
		t.Errorf("PR = %+v", pr.Data)
	}
	if pr.Data.Base != "#branch:main" || pr.Data.Head != "#branch:feature/widget" {
		t.Errorf("PR base = %q, head = %q", pr.Data.Base, pr.Data.Head)
	}

	posts := social.GetRepositoryPosts(opts.Workspace, opts.Workspace.RepoURL, "", nil)
	if !posts.Success {
		t.Fatalf("GetRepositoryPosts() failed: %s", posts.Error.Message)
	}
	var sawPost bool
	for _, p := range posts.Data {
		if p.Content == "Hello world" {
			sawPost = true
		}
	}
	if !sawPost {
		t.Errorf("imported post not found in %d posts", len(posts.Data))
	}
}

func TestRun_PRTipsComeFromTheForge(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.revPlan.PRs[0].BaseSHA = "1234567890abcdef1234567890abcdef12345678"
	adapter.revPlan.PRs[0].HeadSHA = "fedcba0987654321fedcba0987654321fedcba09"
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	msg := findCommit(t, opts.Workspace.Dir, "gitmsg/review", "Add widget")
	if got := msg.Header.Fields["base-tip"]; got != "1234567890ab" {
		t.Errorf("base-tip = %q, want the forge id", got)
	}
	if got := msg.Header.Fields["head-tip"]; got != "fedcba098765" {
		t.Errorf("head-tip = %q, want the forge id", got)
	}
	// The local base branch is behind the forge, so its tip is not what was stamped.
	localTip, err := git.ReadRef(opts.Workspace.Dir, "main")
	if err != nil {
		t.Fatalf("ReadRef(main) error = %v", err)
	}
	if localTip[:12] == msg.Header.Fields["base-tip"] {
		t.Error("base-tip was read from the local branch, not the forge")
	}
}

// prTipEdit returns the tips on the one edit commit of the imported pull request.
func prTipEdit(t *testing.T, workdir string) (baseTip, headTip string) {
	t.Helper()
	var edits int
	for _, c := range branchCommits(t, workdir, "gitmsg/review") {
		msg := protocol.ParseMessage(c.Message)
		if msg == nil || msg.Header.Fields["edits"] == "" {
			continue
		}
		edits++
		baseTip, headTip = msg.Header.Fields["base-tip"], msg.Header.Fields["head-tip"]
	}
	if edits != 1 {
		t.Fatalf("edit commits on gitmsg/review = %d, want 1", edits)
	}
	return baseTip, headTip
}

func TestRun_UpdateRestampsCorrectedTips(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.revPlan.PRs[0].BaseSHA = "1111111111111111"
	adapter.revPlan.PRs[0].HeadSHA = "2222222222222222"
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	before := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/review"))

	updateOpts := opts
	updateOpts.Update = true
	stats, _, err := Run(adapter, updateOpts)
	if err != nil {
		t.Fatalf("matching Run() error = %v", err)
	}
	if stats.UpdatedPRs != 0 {
		t.Errorf("UpdatedPRs = %d, want 0 when the forge ids match the stored tips", stats.UpdatedPRs)
	}
	if got := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/review")); got != before {
		t.Errorf("gitmsg/review commits = %d, want %d (unchanged)", got, before)
	}

	adapter.revPlan.PRs[0].BaseSHA = "3333333333333333"
	adapter.revPlan.PRs[0].HeadSHA = "4444444444444444"
	stats, _, err = Run(adapter, updateOpts)
	if err != nil {
		t.Fatalf("correcting Run() error = %v", err)
	}
	if stats.UpdatedPRs != 1 {
		t.Errorf("UpdatedPRs = %d, want 1 when the forge ids moved", stats.UpdatedPRs)
	}
	baseTip, headTip := prTipEdit(t, opts.Workspace.Dir)
	if baseTip != "333333333333" || headTip != "444444444444" {
		t.Errorf("edit tips = %q..%q, want the corrected forge ids", baseTip, headTip)
	}
}

func TestRun_SkipsAlreadyImported(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	before := map[string]int{}
	for _, branch := range []string{"gitmsg/pm", "gitmsg/release", "gitmsg/review", "gitmsg/social"} {
		before[branch] = len(branchCommits(t, opts.Workspace.Dir, branch))
	}

	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if stats.Total() != 0 {
		t.Errorf("second run imported %d items, want 0 (%+v)", stats.Total(), stats)
	}
	if stats.Skipped != 8 {
		t.Errorf("Skipped = %d, want 8", stats.Skipped)
	}
	for branch, n := range before {
		if got := len(branchCommits(t, opts.Workspace.Dir, branch)); got != n {
			t.Errorf("%s commits = %d, want %d (unchanged)", branch, got, n)
		}
	}
	// The mapped IDs are handed to the adapter so a real one can skip fetching them.
	for _, key := range []string{"issue:1", "issue:2", "milestone:v1.0", "pr:7", "post:9"} {
		if !adapter.seenSkips[key] {
			t.Errorf("SkipExternalIDs is missing %s: %v", key, adapter.seenSkips)
		}
	}
}

func TestRun_ResumesFromPartialMapping(t *testing.T) {
	opts := newRunOptions(t)
	seeds, err := git.FastImportCommits(opts.Workspace.Dir, "gitmsg/pm", []string{"Seed"}, []time.Time{fakeCreatedAt})
	if err != nil {
		t.Fatalf("FastImportCommits() error = %v", err)
	}
	seeded := &MappingFile{Items: map[string]MappedItem{
		MappingKey("github", "issue", "1"): {Hash: seeds[0], Branch: "gitmsg/pm", Type: "issue"},
	}}
	if err := WriteMapping(gitmsg.Workspace{Now: time.Now()}, opts.CacheDir, opts.RepoURL, "", seeded); err != nil {
		t.Fatalf("WriteMapping() error = %v", err)
	}

	adapter := newFakeAdapter()
	stats, _, err := Run(adapter, Options{
		Workspace: gitmsg.ReadWorkspace(opts.Workspace.Dir), RepoURL: opts.RepoURL, CacheDir: opts.CacheDir,
		Extensions: []string{"pm"}, WorkspaceSyncs: opts.WorkspaceSyncs,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Issues != 1 {
		t.Errorf("Issues = %d, want 1 (only the unmapped issue)", stats.Issues)
	}
	if stats.Milestones != 1 {
		t.Errorf("Milestones = %d, want 1", stats.Milestones)
	}
	if stats.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", stats.Skipped)
	}
	if !adapter.seenSkips["issue:1"] {
		t.Errorf("SkipExternalIDs = %v, want issue:1", adapter.seenSkips)
	}
	for _, c := range branchCommits(t, opts.Workspace.Dir, "gitmsg/pm") {
		if msg := protocol.ParseMessage(c.Message); msg != nil && msg.Content == "First issue\n\nBody one" {
			t.Error("already-mapped issue was imported again")
		}
	}
	// The pre-existing entry survives, alongside the newly imported ones.
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	if mapping.GetHash(MappingKey("github", "issue", "1")) != seeds[0] {
		t.Errorf("seeded mapping entry was overwritten: %+v", mapping.Items)
	}
	if !mapping.IsMapped(MappingKey("github", "issue", "2")) {
		t.Error("mapping is missing the newly imported issue 2")
	}
}

// TestRun_mappingOfAnotherWorkspace: a mapping that an import into another workspace wrote does not skip an item whose commit this workspace does not have, so the run imports it, and a sub-issue gets its parent.
func TestRun_mappingOfAnotherWorkspace(t *testing.T) {
	first := newRunOptions(t)
	first.Extensions = []string{"pm"}
	root := ImportIssue{ExternalID: "1", Number: 1, Title: "Root", State: "open", CreatedAt: fakeCreatedAt}
	if _, _, err := Run(&fakeAdapter{pmPlan: &PMPlan{Issues: []ImportIssue{root}}}, first); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	second := newRunOptions(t)
	second.CacheDir, second.Extensions, second.Update = first.CacheDir, first.Extensions, true
	child := ImportIssue{ExternalID: "2", Number: 2, Title: "Child", State: "open", ParentID: "1", CreatedAt: fakeCreatedAt}
	stats, _, err := Run(&fakeAdapter{pmPlan: &PMPlan{Issues: []ImportIssue{root, child}}}, second)
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if stats.Issues != 2 || len(stats.Errors) != 0 {
		t.Fatalf("stats = %+v, want 2 issues and no error", stats)
	}
	mapping, err := readMappingFile(second.CacheDir, second.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	rootHash, childHash := mapping.GetHash(MappingKey("github", "issue", "1")), mapping.GetHash(MappingKey("github", "issue", "2"))
	if !git.CommitExists(second.Workspace.Dir, rootHash) {
		t.Errorf("the mapping names %s for the root issue, want a commit of the second workspace", rootHash)
	}
	got, err := pm.GetPMItem(protocol.CommitKey{RepoURL: second.Workspace.RepoURL, Hash: childHash})
	if err != nil {
		t.Fatalf("GetPMItem(child) error = %v", err)
	}
	if got.Parent.Hash != "" || got.Root.Hash != rootHash {
		t.Errorf("child parent = %q, root = %q, want the root %q", got.Parent.Hash, got.Root.Hash, rootHash)
	}
}

// TestRun_keepsAnEntryOnItsBranch: an entry whose commit is on its branch or on the origin tracking ref of its branch, by its short or its full hash, stays and its item is not imported again; an entry whose commit is not on its branch, or whose branch the workspace does not have, goes and its item is imported; a second run imports nothing.
func TestRun_keepsAnEntryOnItsBranch(t *testing.T) {
	opts := newRunOptions(t)
	opts.Extensions = []string{"pm"}
	seeds, err := git.FastImportCommits(opts.Workspace.Dir, "gitmsg/pm", []string{"Seed one", "Seed two"}, []time.Time{fakeCreatedAt, fakeCreatedAt})
	if err != nil {
		t.Fatalf("FastImportCommits() error = %v", err)
	}
	full, err := git.ExecGit(opts.Workspace.Dir, []string{"rev-parse", seeds[1]})
	if err != nil {
		t.Fatalf("rev-parse error = %v", err)
	}
	fullHash := strings.TrimSpace(full.Stdout)
	tracked, err := git.FastImportCommits(opts.Workspace.Dir, "gitmsg/tracked", []string{"Seed three"}, []time.Time{fakeCreatedAt})
	if err != nil {
		t.Fatalf("FastImportCommits() error = %v", err)
	}
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/gitmsg/tracked", tracked[0]}, {"update-ref", "-d", "refs/heads/gitmsg/tracked"}} {
		if _, err := git.ExecGit(opts.Workspace.Dir, args); err != nil {
			t.Fatalf("git %v error = %v", args, err)
		}
	}
	seeded := &MappingFile{Items: map[string]MappedItem{
		MappingKey("github", "milestone", "v1.0"):    {Hash: tracked[0], Branch: "gitmsg/tracked", Type: "milestone"},
		MappingKey("github", "issue", "1"):           {Hash: fullHash, Branch: "gitmsg/pm", Type: "issue"},
		MappingKey("github", "issue", "2"):           {Hash: "0123456789ab", Branch: "gitmsg/pm", Type: "issue"},
		MappingKey("github", "issue-comment", "100"): {Hash: seeds[1], Branch: "gitmsg/gone", Type: "issue-comment"},
	}}
	if err := WriteMapping(gitmsg.Workspace{Now: time.Now()}, opts.CacheDir, opts.RepoURL, "", seeded); err != nil {
		t.Fatalf("WriteMapping() error = %v", err)
	}
	stats, _, err := Run(newFakeAdapter(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Milestones != 0 || stats.Issues != 1 || stats.Comments != 1 || len(stats.Errors) != 0 {
		t.Errorf("stats = %+v, want issue 2 and comment 100 imported and no error", stats)
	}
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	if mapping.GetHash(MappingKey("github", "milestone", "v1.0")) != tracked[0] || mapping.GetHash(MappingKey("github", "issue", "1")) != fullHash {
		t.Errorf("mapping = %+v, want the entries on their branch kept", mapping.Items)
	}
	if h := mapping.GetHash(MappingKey("github", "issue", "2")); h == "0123456789ab" || !git.CommitExists(opts.Workspace.Dir, h) {
		t.Errorf("issue 2 maps to %q, want the commit of this run", h)
	}
	if item := mapping.Items[MappingKey("github", "issue-comment", "100")]; item.Branch == "gitmsg/gone" {
		t.Errorf("comment 100 = %+v, want the commit of this run", item)
	}
	again, _, err := Run(newFakeAdapter(), opts)
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if again.Total() != 0 {
		t.Errorf("second run stats = %+v, want nothing imported", again)
	}
}

// TestRun_dryRunCountsAfterTheMappingCheck: a dry run over the mapping of another workspace counts each item as new and gives one note with the count of the entries that it dropped.
func TestRun_dryRunCountsAfterTheMappingCheck(t *testing.T) {
	first := newRunOptions(t)
	if _, _, err := Run(newFakeAdapter(), first); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	second := newRunOptions(t)
	second.CacheDir, second.DryRun, second.Counts = first.CacheDir, true, &ItemCounts{}
	var notes []string
	second.OnProgress = func(ev ProgressEvent) {
		if ev.Phase == PhaseCount && ev.Detail != "" {
			notes = append(notes, ev.Detail)
		}
	}
	stats, _, err := Run(newFakeAdapter(), second)
	if err != nil {
		t.Fatalf("dry Run() error = %v", err)
	}
	if stats.Milestones != 1 || stats.Issues != 2 || stats.Releases != 1 || stats.PRs != 1 || stats.Posts != 1 {
		t.Errorf("dry-run stats = %+v, want each item counted as new", stats)
	}
	if want := []string{"Dropped 8 entries of the mapping whose commit is not in the workspace"}; !slices.Equal(notes, want) {
		t.Errorf("notes = %q, want %q", notes, want)
	}
	mapping, err := ReadMapping(second.Workspace, second.CacheDir, second.RepoURL, "")
	if err != nil {
		t.Fatalf("ReadMapping() error = %v", err)
	}
	found := ItemCounts{Issues: 2, PRs: 1, Releases: 1, Discussions: 1}
	if got := CountMapped(mapping, found); got != (ItemCounts{}) || mapping.Dropped != 8 {
		t.Errorf("imported counts of the plan = %+v with %d dropped, want none imported and 8 dropped", got, mapping.Dropped)
	}
}

// TestRun_SocialMappingRecordsConfiguredBranch: the mapping's social entries
// carry the branch the commits landed on, not a literal default.
func TestRun_SocialMappingRecordsConfiguredBranch(t *testing.T) {
	opts := newRunOptions(t)
	if err := gitmsg.SetExtConfigValue(opts.Workspace.Dir, "social", "branch", "gitmsg/custom-social"); err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}
	adapter := newFakeAdapter()
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/custom-social")); n != 3 {
		t.Errorf("configured social branch commits = %d, want 3", n)
	}
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	for key, item := range mapping.Items {
		if item.Type != "post" && item.Type != "comment" && item.Type != "issue-comment" && item.Type != "discussion-comment" {
			continue
		}
		if item.Branch != "gitmsg/custom-social" {
			t.Errorf("mapping %s branch = %q, want the configured social branch", key, item.Branch)
		}
	}
}

func TestRun_DryRunWritesNothing(t *testing.T) {
	opts := newRunOptions(t)
	opts.DryRun = true
	stats, _, err := Run(newFakeAdapter(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Issues != 2 || stats.Milestones != 1 || stats.Releases != 1 || stats.PRs != 1 || stats.Posts != 1 {
		t.Errorf("dry-run stats = %+v", stats)
	}
	for _, branch := range []string{"gitmsg/pm", "gitmsg/release", "gitmsg/review", "gitmsg/social"} {
		if n := len(branchCommits(t, opts.Workspace.Dir, branch)); n != 0 {
			t.Errorf("dry run created %d commits on %s", n, branch)
		}
	}
	path := ResolveMappingPath(opts.CacheDir, opts.RepoURL, "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("dry run wrote a mapping file at %s", path)
	}
	if _, err := os.Stat(filepath.Join(opts.CacheDir, "imports")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(opts.CacheDir, "imports"))
		if len(entries) != 0 {
			t.Errorf("dry run left %d files under imports/", len(entries))
		}
	}
}

func TestRun_FetchErrorIsReportedAndOtherExtensionsContinue(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.pmErr = fmt.Errorf("gh api: boom")
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(stats.Errors) != 1 || stats.Errors[0].Type != "pm" {
		t.Fatalf("Errors = %+v, want one pm error", stats.Errors)
	}
	if stats.Issues != 0 {
		t.Errorf("Issues = %d, want 0", stats.Issues)
	}
	if stats.Releases != 1 || stats.PRs != 1 || stats.Posts != 1 {
		t.Errorf("other extensions did not run: %+v", stats)
	}
}

func TestRun_ClosedStatesResolveOnTheCanonicalItem(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.pmPlan.Milestones[0].State = "closed"
	adapter.revPlan.PRs[0].State = "closed"
	adapter.revPlan.PRs[0].ClosedAt = fakeClosedAt
	adapter.revPlan.PRs = append(adapter.revPlan.PRs, ImportPR{
		ExternalID: "8", Number: 8, Title: "Merged widget", State: "merged",
		BaseBranch: "main", HeadBranch: "feature/merged", MergedAt: fakeClosedAt,
		AuthorName: "Bob", AuthorEmail: "bob@example.com", CreatedAt: fakeCreatedAt,
	})
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	repoURL := gitmsg.ReadWorkspace(opts.Workspace.Dir).RepoURL

	milestones := pm.GetMilestones(gitmsg.Workspace{}, repoURL, "gitmsg/pm", nil, "", 100)
	if !milestones.Success {
		t.Fatalf("GetMilestones() failed: %s", milestones.Error.Message)
	}
	if len(milestones.Data) != 1 {
		t.Fatalf("GetMilestones() returned %d, want 1", len(milestones.Data))
	}
	if milestones.Data[0].State != pm.StateClosed {
		t.Errorf("milestone State = %q, want closed", milestones.Data[0].State)
	}

	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	closedPR := review.GetPR(gitmsg.Workspace{}, protocol.CreateRef(protocol.RefTypeCommit, mapping.GetHash(MappingKey("github", "pr", "7")), repoURL, ""))
	if !closedPR.Success {
		t.Fatalf("GetPR() failed: %s", closedPR.Error.Message)
	}
	if closedPR.Data.State != "closed" {
		t.Errorf("PR 7 State = %q, want closed", closedPR.Data.State)
	}

	// A merged PR with no merge commit cannot carry merge-base/merge-head
	// (GITREVIEW.md 1.5), so it is imported as open with a reported error.
	var sawMergeError bool
	for _, e := range stats.Errors {
		if e.Type == "pr-state" {
			sawMergeError = true
		}
	}
	if !sawMergeError {
		t.Errorf("Errors = %+v, want a pr-state error for the unresolvable merge", stats.Errors)
	}
	mergedPR := review.GetPR(gitmsg.Workspace{}, protocol.CreateRef(protocol.RefTypeCommit, mapping.GetHash(MappingKey("github", "pr", "8")), repoURL, ""))
	if !mergedPR.Success {
		t.Fatalf("GetPR() failed: %s", mergedPR.Error.Message)
	}
	if mergedPR.Data.State != "open" {
		t.Errorf("PR 8 State = %q, want open (merge state was not recordable)", mergedPR.Data.State)
	}
}

func TestRun_SelectedExtensionsOnly(t *testing.T) {
	opts := newRunOptions(t)
	opts.Extensions = []string{"release"}
	stats, _, err := Run(newFakeAdapter(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Releases != 1 || stats.Issues != 0 || stats.PRs != 0 || stats.Posts != 0 {
		t.Errorf("stats = %+v, want releases only", stats)
	}
	if n := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/pm")); n != 0 {
		t.Errorf("gitmsg/pm commits = %d, want 0", n)
	}
}

func TestRun_ImportsIssueParents(t *testing.T) {
	opts := newRunOptions(t)
	opts.Extensions = []string{"pm"}
	opts.Update = true
	adapter := &fakeAdapter{pmPlan: &PMPlan{Issues: []ImportIssue{
		{ExternalID: "3", Number: 3, Title: "Grandchild", State: "open", ParentID: "2", CreatedAt: fakeCreatedAt},
		{ExternalID: "2", Number: 2, Title: "Child", State: "open", ParentID: "1", CreatedAt: fakeCreatedAt},
		{ExternalID: "1", Number: 1, Title: "Root", State: "open", CreatedAt: fakeCreatedAt},
	}}}
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(stats.Errors) != 0 {
		t.Fatalf("Errors = %+v, want none", stats.Errors)
	}
	mapping, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	repoURL := gitmsg.ReadWorkspace(opts.Workspace.Dir).RepoURL
	item := func(id string) *pm.PMItem {
		t.Helper()
		got, err := pm.GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: mapping.GetHash(MappingKey("github", "issue", id))})
		if err != nil {
			t.Fatalf("GetPMItem(%s) error = %v", id, err)
		}
		return got
	}
	rootHash, childHash := mapping.GetHash(MappingKey("github", "issue", "1")), mapping.GetHash(MappingKey("github", "issue", "2"))
	if child := item("2"); child.Parent.Hash != "" || child.Root.Hash != rootHash {
		t.Errorf("level 1 parent = %q, root = %q, want root %q alone", child.Parent.Hash, child.Root.Hash, rootHash)
	}
	if grandchild := item("3"); grandchild.Parent.Hash != childHash || grandchild.Root.Hash != rootHash {
		t.Errorf("level 2 parent = %q, root = %q, want parent %q and root %q", grandchild.Parent.Hash, grandchild.Root.Hash, childHash, rootHash)
	}
	if root := item("1"); root.Parent.Hash != "" || root.Root.Hash != "" {
		t.Errorf("root issue parent = %q, root = %q, want none", root.Parent.Hash, root.Root.Hash)
	}

	before := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/pm"))
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if got := len(branchCommits(t, opts.Workspace.Dir, "gitmsg/pm")); got != before {
		t.Errorf("gitmsg/pm commits = %d after a second run, want %d", got, before)
	}
}

// rawColumns reads the columns of one row of an extension table as the database holds them, "NULL" for a NULL.
func rawColumns(t *testing.T, table, hash string, columns []string) []string {
	t.Helper()
	got, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		exprs := make([]string, len(columns))
		for i, c := range columns {
			exprs[i] = "CASE WHEN " + c + " IS NULL THEN 'NULL' ELSE CAST(" + c + " AS TEXT) END"
		}
		values := make([]string, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		err := db.QueryRow("SELECT "+strings.Join(exprs, ", ")+" FROM "+table+" WHERE hash = ?", hash).Scan(dest...)
		return values, err
	})
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	return got
}

// TestInsertItems_storedNullColumns: an absent field of a pm, review, release and social item is NULL in its table, and a present field is its value, for the single and the batch pm insert.
func TestInsertItems_storedNullColumns(t *testing.T) {
	const repoURL = "https://example.com/null/repo"
	insertCommit := func(hash, branch string) {
		t.Helper()
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: branch, AuthorName: "A", AuthorEmail: "a@example.com", Message: "m", Timestamp: fakeCreatedAt}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
	}
	allNull := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "NULL"
		}
		return out
	}
	pmColumns := []string{"assignees", "due", "start_date", "end_date", "milestone_repo_url", "milestone_hash", "milestone_branch", "sprint_repo_url", "sprint_hash", "sprint_branch", "parent_repo_url", "parent_hash", "parent_branch", "root_repo_url", "root_hash", "root_branch"}
	reviewColumns := []string{"state", "base", "base_tip", "head", "head_tip", "depends_on", "closes", "reviewers", "pull_request_repo_url", "pull_request_hash", "pull_request_branch", "commit_ref", "file", "old_line", "new_line", "old_line_end", "new_line_end", "review_state"}
	releaseColumns := []string{"tag", "version", "artifacts", "artifact_url", "checksums", "signed_by", "sbom"}
	socialColumns := []string{"original_repo_url", "original_hash", "original_branch", "reply_to_repo_url", "reply_to_hash", "reply_to_branch"}
	insertCommit("a00000000001", "gitmsg/pm")
	insertCommit("a00000000002", "gitmsg/review")
	insertCommit("a00000000003", "gitmsg/release")
	insertCommit("a00000000004", "gitmsg/social")
	insertCommit("a00000000005", "gitmsg/pm")
	for _, err := range []error{
		pm.InsertPMItem(pm.PMItem{RepoURL: repoURL, Hash: "a00000000001", Branch: "gitmsg/pm", Type: "issue", State: "open"}),
		pm.InsertPMItems([]pm.PMItem{{RepoURL: repoURL, Hash: "a00000000005", Branch: "gitmsg/pm", Type: "issue", State: "open"}}),
		review.InsertReviewItem(review.ReviewItem{RepoURL: repoURL, Hash: "a00000000002", Branch: "gitmsg/review", Type: "pull-request"}),
		releasepkg.InsertReleaseItem(releasepkg.ReleaseItem{RepoURL: repoURL, Hash: "a00000000003", Branch: "gitmsg/release"}),
		social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: "a00000000004", Branch: "gitmsg/social", Type: "post"}),
	} {
		if err != nil {
			t.Fatalf("insert an item with no optional field: %v", err)
		}
	}
	for _, c := range []struct {
		table, hash string
		columns     []string
	}{
		{"pm_items", "a00000000001", pmColumns},
		{"review_items", "a00000000002", reviewColumns},
		{"release_items", "a00000000003", releaseColumns},
		{"social_items", "a00000000004", socialColumns},
		{"pm_items", "a00000000005", pmColumns},
	} {
		if got, want := rawColumns(t, c.table, c.hash, c.columns), allNull(len(c.columns)); !slices.Equal(got, want) {
			t.Errorf("%s absent fields = %v, want %v", c.table, got, want)
		}
	}
	const other = "https://example.com/other/repo"
	pmMsg := protocol.ParseMessage("Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; assignees=\"b@example.com\"; due=\"2025-01-02\"; start=\"2025-01-01\"; end=\"2025-01-03\"; milestone=\"" + other + "#commit:b00000000001@gitmsg/pm\"; sprint=\"" + other + "#commit:b00000000002@gitmsg/pm\"; parent=\"" + other + "#commit:b00000000003@gitmsg/pm\"; root=\"" + other + "#commit:b00000000004@gitmsg/pm\"; v=\"0.1.0\"")
	reviewMsg := protocol.ParseMessage("Feedback\n\nGitMsg: ext=\"review\"; type=\"feedback\"; state=\"open\"; base=\"#branch:main\"; base-tip=\"c00000000001\"; head=\"#branch:feature\"; head-tip=\"c00000000002\"; depends-on=\"#commit:c00000000003\"; closes=\"#commit:c00000000004\"; reviewers=\"r@example.com\"; pull-request=\"" + other + "#commit:c00000000005@gitmsg/review\"; commit=\"c00000000006\"; file=\"a.go\"; old-line=\"3\"; new-line=\"4\"; old-line-end=\"5\"; new-line-end=\"6\"; review-state=\"approved\"; v=\"0.1.0\"")
	releaseMsg := protocol.ParseMessage("Release\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; version=\"1.0.0\"; artifacts=\"a.tar.gz\"; artifact-url=\"https://example.com/dl\"; checksums=\"SHA256SUMS\"; signed-by=\"KEY\"; sbom=\"sbom.json\"; v=\"0.1.0\"")
	if pmMsg == nil || reviewMsg == nil || releaseMsg == nil {
		t.Fatal("parse a message with every optional field")
	}
	insertCommit("a00000000011", "gitmsg/pm")
	insertCommit("a00000000012", "gitmsg/review")
	insertCommit("a00000000013", "gitmsg/release")
	insertCommit("a00000000014", "gitmsg/social")
	insertCommit("a00000000015", "gitmsg/pm")
	for _, err := range []error{
		pm.InsertPMItem(pm.MessageToPMItem(pmMsg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: "a00000000011"}, Branch: "gitmsg/pm"})),
		review.InsertReviewItem(review.MessageToReviewItem(reviewMsg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: "a00000000012"}, Branch: "gitmsg/review"})),
		releasepkg.InsertReleaseItem(releasepkg.MessageToReleaseItem(releaseMsg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: "a00000000013"}, Branch: "gitmsg/release"})),
		social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: "a00000000014", Branch: "gitmsg/social", Type: "comment", OriginalRepoURL: sql.Null[protocol.RepoID]{V: other, Valid: true}, OriginalHash: "d00000000001", OriginalBranch: "gitmsg/social", ReplyTo: protocol.ResolvedRef{RepoURL: other, Hash: "d00000000002", Branch: "gitmsg/social"}}),
		pm.InsertPMItems([]pm.PMItem{pm.MessageToPMItem(pmMsg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: "a00000000015"}, Branch: "gitmsg/pm"})}),
	} {
		if err != nil {
			t.Fatalf("insert an item with each optional field: %v", err)
		}
	}
	for _, c := range []struct {
		table, hash string
		columns     []string
		want        []string
	}{
		{"pm_items", "a00000000011", pmColumns, []string{"b@example.com", "2025-01-02", "2025-01-01", "2025-01-03", other, "b00000000001", "gitmsg/pm", other, "b00000000002", "gitmsg/pm", other, "b00000000003", "gitmsg/pm", other, "b00000000004", "gitmsg/pm"}},
		{"review_items", "a00000000012", reviewColumns, []string{"open", "#branch:main", "c00000000001", "#branch:feature", "c00000000002", "#commit:c00000000003", "#commit:c00000000004", "r@example.com", other, "c00000000005", "gitmsg/review", "c00000000006", "a.go", "3", "4", "5", "6", "approved"}},
		{"release_items", "a00000000013", releaseColumns, []string{"v1.0.0", "1.0.0", "a.tar.gz", "https://example.com/dl", "SHA256SUMS", "KEY", "sbom.json"}},
		{"social_items", "a00000000014", socialColumns, []string{other, "d00000000001", "gitmsg/social", other, "d00000000002", "gitmsg/social"}},
		{"pm_items", "a00000000015", pmColumns, []string{"b@example.com", "2025-01-02", "2025-01-01", "2025-01-03", other, "b00000000001", "gitmsg/pm", other, "b00000000002", "gitmsg/pm", other, "b00000000003", "gitmsg/pm", other, "b00000000004", "gitmsg/pm"}},
	} {
		if got := rawColumns(t, c.table, c.hash, c.columns); !slices.Equal(got, c.want) {
			t.Errorf("%s present fields = %v, want %v", c.table, got, c.want)
		}
	}
}

// TestRun_fixedTimeOfTheValue: with the time of the value fixed and no forge time, each first version has that time, the close edit one second more, and an --update with the same time an edit one second after the close, which the reader shows; no commit is later.
func TestRun_fixedTimeOfTheValue(t *testing.T) {
	opts := newRunOptions(t)
	fixed := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	opts.Workspace.Now = fixed
	a := &fakeAdapter{pmPlan: &PMPlan{Issues: []ImportIssue{
		{ExternalID: "1", Number: 1, Title: "Open", State: "open"},
		{ExternalID: "2", Number: 2, Title: "Closed", State: "closed"},
	}}, relPlan: &ReleasePlan{}, revPlan: &ReviewPlan{}, socPlan: &SocialPlan{}}
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	a.pmPlan.Issues[1].Title = "Closed renamed"
	up := opts
	up.Update = true
	if _, _, err := Run(a, up); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	var firsts, edits []time.Time
	for _, c := range branchCommits(t, opts.Workspace.Dir, "gitmsg/pm") {
		if msg := protocol.ParseMessage(c.Message); msg != nil && msg.Header.Fields["edits"] != "" {
			edits = append([]time.Time{c.Timestamp}, edits...)
		} else {
			firsts = append(firsts, c.Timestamp)
		}
	}
	for _, at := range firsts {
		if !at.Equal(fixed) {
			t.Errorf("a first version has the author time %v, want %v", at, fixed)
		}
	}
	if len(edits) != 2 || !edits[0].Equal(fixed.Add(time.Second)) || !edits[1].Equal(fixed.Add(2*time.Second)) {
		t.Errorf("the edits have the author times %v, want %v and %v", edits, fixed.Add(time.Second), fixed.Add(2*time.Second))
	}
	m, err := readMappingFile(opts.CacheDir, opts.RepoURL, "")
	if err != nil {
		t.Fatalf("readMappingFile() error = %v", err)
	}
	if issue := pm.GetIssue(opts.Workspace, "#commit:"+m.GetHash(MappingKey("github", "issue", "2"))[:12]); issue.Data.Subject != "Closed renamed" || issue.Data.State != pm.StateClosed {
		t.Errorf("issue 2 = %q %q, want the renamed closed issue", issue.Data.Subject, issue.Data.State)
	}
}

// TestRun_returnsTheValueAfterTheForks checks that the import returns the workspace value that holds the forks it registers, so the fetch after it fetches them.
func TestRun_returnsTheValueAfterTheForks(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.revPlan.Forks = []string{"https://github.com/alice/widgets-fork"}
	_, ws, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !slices.Equal(ws.Forks, []protocol.RepoID{"https://github.com/alice/widgets-fork"}) {
		t.Errorf("Forks of the returned value = %v, want the registered fork", ws.Forks)
	}
	if len(opts.Workspace.Forks) != 0 {
		t.Errorf("Forks of the value before the import = %v, want none", opts.Workspace.Forks)
	}
}

// TestRun_returnsTheValueReadAtItsEnd: with no fork to register, the returned value is read after the last step, so the fetch after a long import has its time.
func TestRun_returnsTheValueReadAtItsEnd(t *testing.T) {
	opts := newRunOptions(t)
	opts.Workspace.Now = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	var end time.Time
	opts.OnProgress = func(ev ProgressEvent) {
		if ev.Phase == PhaseDone {
			end = time.Now()
		}
	}
	adapter := newFakeAdapter()
	adapter.revPlan.Forks = nil
	_, ws, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if end.IsZero() || ws.Now.Before(end) || ws.Today != ws.Now.UTC().Format(time.DateOnly) {
		t.Errorf("Now of the returned value = %v, Today %q, want the time after the last step %v", ws.Now, ws.Today, end)
	}
}

// TestImportRelease_updateKeepsTheVersion: an update of an imported release keeps the version that the release has, so a new rule of the version from the tag changes no release that exists.
func TestImportRelease_updateKeepsTheVersion(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.relPlan.Releases[0].Tag, adapter.relPlan.Releases[0].Version = "release-1", "1.0.0"
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	adapter.relPlan.Releases[0].Version = ""
	adapter.relPlan.Releases[0].Body += " (new)"
	update := opts
	update.Update = true
	if _, _, err := Run(adapter, update); err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	commits := branchCommits(t, opts.Workspace.Dir, "gitmsg/release")
	if len(commits) != 2 {
		t.Fatalf("release commits = %d, want the release and its edit", len(commits))
	}
	for _, c := range commits {
		if msg := protocol.ParseMessage(c.Message); msg == nil || msg.Header.Fields["version"] != "1.0.0" {
			t.Errorf("release commit %s has the version %q, want the version of the release kept", c.Hash, msg.Header.Fields["version"])
		}
	}
}

// TestImportRelease_versionOfTheSpecForm: the import writes the version field only in the form of the spec, so a forge tag v1.0 gives a release with no version field, and each reader gets the version from the tag by the rule.
func TestImportRelease_versionOfTheSpecForm(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	first := adapter.relPlan.Releases[0]
	adapter.relPlan.Releases = nil
	for _, tag := range []string{"v1.0", "1.0", "v2.0.0"} {
		r := first
		r.ExternalID, r.Name, r.Tag, r.Version = tag, tag, tag, resolve.VersionOf(tag, "")
		adapter.relPlan.Releases = append(adapter.relPlan.Releases, r)
	}
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := map[string]string{"v1.0": "", "1.0": "", "v2.0.0": "2.0.0"}
	for _, c := range branchCommits(t, opts.Workspace.Dir, "gitmsg/release") {
		msg := protocol.ParseMessage(c.Message)
		if msg == nil {
			t.Fatalf("release commit %s has no message", c.Hash)
		}
		tag := msg.Header.Fields["tag"]
		if got := msg.Header.Fields["version"]; got != want[tag] {
			t.Errorf("the release of the tag %q has the version field %q, want %q", tag, got, want[tag])
		}
	}
	releases := releasepkg.GetReleases(opts.Workspace, opts.Workspace.RepoURL, "", "", 0)
	for _, rel := range releases.Data {
		if rel.Version != want[rel.Tag] {
			t.Errorf("the cache row of the tag %q has the version %q, want %q", rel.Tag, rel.Version, want[rel.Tag])
		}
	}
	if len(releases.Data) != len(want) {
		t.Errorf("releases = %d, want %d", len(releases.Data), len(want))
	}
}

// TestImport_quoteInAForgeValue: a forge author and label with a quote get the safe form, and a pull request or a release whose branch or tag has a quote is left out with an import error while the others are written.
func TestImport_quoteInAForgeValue(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.pmPlan.Issues[0].AuthorName, adapter.pmPlan.Issues[0].Labels = `Ann "A" Lee`, []string{`say "hi"`}
	pr := adapter.revPlan.PRs[0]
	pr.ExternalID, pr.Number, pr.Title, pr.HeadBranch = "8", 8, "Quoted head", `feature/"x"`
	adapter.revPlan.PRs = append(adapter.revPlan.PRs, pr)
	rel := adapter.relPlan.Releases[0]
	rel.ExternalID, rel.Name, rel.Tag, rel.Version = `v2"`, "Quoted tag", `v2"`, ""
	adapter.relPlan.Releases = append(adapter.relPlan.Releases, rel)
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Issues != 2 || stats.PRs != 1 || stats.Releases != 1 {
		t.Errorf("stats = %+v, want 2 issues, 1 pull request and 1 release", stats)
	}
	left := map[string]bool{}
	for _, e := range stats.Errors {
		if strings.Contains(e.Message, "has a quote or a line break") {
			left[e.Type+" "+e.ExternalID] = true
		}
	}
	if !left["pr 8"] || !left[`release v2"`] || len(left) != 2 {
		t.Errorf("errors = %+v, want the pull request 8 and the release v2\"", stats.Errors)
	}
	issue := findCommit(t, opts.Workspace.Dir, "gitmsg/pm", "First issue")
	if issue.Header.Fields["origin-author-name"] != "Ann 'A' Lee" || issue.Header.Fields["labels"] != "area/say-'hi'" {
		t.Errorf("issue fields = %v, want the safe form of the author and the label", issue.Header.Fields)
	}
}

// TestImport_headerLineInAForgeBody: an issue whose forge body has a line that starts with "GitMsg: " is left out with an import error, and the others are written.
func TestImport_headerLineInAForgeBody(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	issue := adapter.pmPlan.Issues[0]
	issue.ExternalID, issue.Number, issue.Title, issue.Body = "9", 9, "Header body", "Intro\nGitMsg: ext=\"social\"; v=\"0.1.0\""
	adapter.pmPlan.Issues = append(adapter.pmPlan.Issues, issue)
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Issues != 2 || len(stats.Errors) != 1 || stats.Errors[0].Type != "issue" || stats.Errors[0].ExternalID != "9" || !strings.Contains(stats.Errors[0].Message, `starts with "GitMsg: "`) {
		t.Errorf("stats = %+v, want 2 issues and an import error for the issue 9", stats)
	}
}

// TestImportRelease_assetNameThatIsNoFilename: a forge asset name with a slash is left out of the release, and the release is written.
func TestImportRelease_assetNameThatIsNoFilename(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.relPlan.Releases[0].Artifacts = []string{"ok.zip", "dir/x.zip", "../up.zip"}
	adapter.relPlan.Releases[0].SBOM = "dir/sbom.spdx.json"
	adapter.relPlan.Releases[0].Checksums = "SHA256SUMS"
	stats, _, err := Run(adapter, opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stats.Releases != 1 || len(stats.Errors) != 0 {
		t.Errorf("stats = %+v, want 1 release and no error", stats)
	}
	msg := findCommit(t, opts.Workspace.Dir, "gitmsg/release", "v1.0.0")
	if msg.Header.Fields["artifacts"] != "ok.zip" || msg.Header.Fields["sbom"] != "" || msg.Header.Fields["checksums"] != "SHA256SUMS" {
		t.Errorf("release fields = %v, want only the plain names", msg.Header.Fields)
	}
}

// TestImportUpdate_assetNameThatIsNoFilename: an --update leaves out a forge asset name that is no plain filename and writes the other changes of the release.
func TestImportUpdate_assetNameThatIsNoFilename(t *testing.T) {
	opts := newRunOptions(t)
	adapter := newFakeAdapter()
	adapter.relPlan.Releases[0].Artifacts = []string{"ok.zip"}
	adapter.relPlan.Releases[0].Checksums = "SHA256SUMS"
	if _, _, err := Run(adapter, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	adapter.relPlan.Releases[0].Artifacts = []string{"ok.zip", "dir/x.zip"}
	adapter.relPlan.Releases[0].SBOM = "../sbom.spdx.json"
	adapter.relPlan.Releases[0].Checksums = "SHA512SUMS"
	stats, _, err := Run(adapter, nextRun(opts))
	if err != nil {
		t.Fatalf("update Run() error = %v", err)
	}
	if stats.UpdatedReleases != 1 || len(stats.Errors) != 0 {
		t.Errorf("stats = %+v, want 1 updated release and no error", stats)
	}
	rel := releasepkg.GetReleases(opts.Workspace, opts.Workspace.RepoURL, "", "", 0)
	if !rel.Success || len(rel.Data) != 1 || len(rel.Data[0].Artifacts) != 1 || rel.Data[0].Artifacts[0] != "ok.zip" || rel.Data[0].SBOM != "" || rel.Data[0].Checksums != "SHA512SUMS" {
		t.Errorf("release = %+v, want only the plain names and the new checksums", rel.Data)
	}
}

// TestRun_refusesAnUnreadableSocialConfig: over a social config that cannot be read, an import writes no post and no comment, gives an import error with the error of the read, and imports the other items.
func TestRun_refusesAnUnreadableSocialConfig(t *testing.T) {
	opts := newRunOptions(t)
	if err := gitmsg.SetExtConfigValue(opts.Workspace.Dir, "social", "branch", "gitmsg/custom-social"); err != nil {
		t.Fatal(err)
	}
	testutil.DamageExtConfig(t, opts.Workspace.Dir, "social")
	gitmsg.InvalidateExtConfig(opts.Workspace.Dir, "social")
	stats, _, err := Run(newFakeAdapter(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for _, branch := range []string{"gitmsg/social", "gitmsg/custom-social"} {
		if n := len(branchCommits(t, opts.Workspace.Dir, branch)); n != 0 {
			t.Errorf("the import wrote %d commits on %s", n, branch)
		}
	}
	configErrors := 0
	for _, e := range stats.Errors {
		if strings.Contains(e.Message, "refs/gitmsg/social/config") {
			configErrors++
		}
	}
	if configErrors == 0 || stats.Posts != 0 || stats.Comments != 0 {
		t.Errorf("stats = %+v, want import errors of the config read and no post or comment", stats)
	}
	if stats.Issues != 2 || len(branchCommits(t, opts.Workspace.Dir, "gitmsg/pm")) == 0 {
		t.Errorf("stats = %+v, want the issues imported", stats)
	}
}
