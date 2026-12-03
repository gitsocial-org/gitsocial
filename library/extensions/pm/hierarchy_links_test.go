// hierarchy_links_test.go - Tests for parent/root derivation, cycle detection, and blocked-by resolution
package pm

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// newIssue creates an issue and fails the test if creation did not succeed.
func newIssue(t *testing.T, workdir, subject string, opts CreateIssueOptions) Issue {
	t.Helper()
	res := CreateIssue(gitmsg.ReadWorkspace(workdir), subject, "", opts)
	if !res.Success {
		t.Fatalf("CreateIssue(%q) failed: %s", subject, res.Error.Message)
	}
	return res.Data
}

func TestDeriveHierarchy(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL

	// Mirror the real callers (CLI, TUI): derive the parent/root header refs
	// first, then create the issue carrying them.
	parent := newIssue(t, workdir, "Parent", CreateIssueOptions{})
	childParent, childRoot, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, parent.ID, "")
	if err != nil {
		t.Fatalf("DeriveHierarchy(parent) error = %v", err)
	}
	if childParent != "" {
		t.Errorf("parent = %q, want empty: a direct child of a top-level issue carries only root", childParent)
	}
	if !strings.Contains(childRoot, refHash(t, parent.ID)) {
		t.Errorf("root = %q, want a ref to the top-level issue", childRoot)
	}
	child := newIssue(t, workdir, "Child", CreateIssueOptions{Parent: childParent, Root: childRoot})

	grandParent, grandRoot, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, child.ID, "")
	if err != nil {
		t.Fatalf("DeriveHierarchy(child) error = %v", err)
	}
	if !strings.Contains(grandParent, refHash(t, child.ID)) {
		t.Errorf("parent = %q, want a ref to the child issue", grandParent)
	}
	if !strings.Contains(grandRoot, refHash(t, parent.ID)) {
		t.Errorf("root = %q, want the top-level issue, not the immediate parent", grandRoot)
	}
	grandchild := newIssue(t, workdir, "Grandchild", CreateIssueOptions{Parent: grandParent, Root: grandRoot})

	t.Run("no parent", func(t *testing.T) {
		gotParent, gotRoot, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, "", "")
		if err != nil || gotParent != "" || gotRoot != "" {
			t.Errorf("DeriveHierarchy(\"\") = %q, %q, %v, want empty", gotParent, gotRoot, err)
		}
	})

	t.Run("unknown parent", func(t *testing.T) {
		if _, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, "#commit:ffffffffffff", ""); err == nil {
			t.Error("DeriveHierarchy() with an unknown parent should error")
		}
	})

	t.Run("self parent is refused", func(t *testing.T) {
		_, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, parent.ID, parent.ID)
		if err == nil || !strings.Contains(err.Error(), "own parent") {
			t.Errorf("DeriveHierarchy() error = %v, want an own-parent refusal", err)
		}
	})

	t.Run("cycle is refused", func(t *testing.T) {
		// Making a descendant the parent of its own ancestor would close a loop.
		if _, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, grandchild.ID, parent.ID); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Errorf("DeriveHierarchy(grandchild) error = %v, want a cycle refusal", err)
		}
		if _, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, child.ID, parent.ID); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Errorf("DeriveHierarchy(child) error = %v, want a cycle refusal", err)
		}
		if _, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, grandchild.ID, child.ID); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Errorf("DeriveHierarchy(grandchild, self=child) error = %v, want a cycle refusal", err)
		}
	})

	t.Run("reparenting outside the ancestry is allowed", func(t *testing.T) {
		other := newIssue(t, workdir, "Other top-level", CreateIssueOptions{})
		if _, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, other.ID, grandchild.ID); err != nil {
			t.Errorf("DeriveHierarchy() error = %v, want it allowed", err)
		}
	})
}

// refHash returns the commit hash inside an issue ref.
func refHash(t *testing.T, issueRef string) string {
	t.Helper()
	hash := issueRef
	if i := strings.Index(hash, "#commit:"); i >= 0 {
		hash = hash[i+len("#commit:"):]
	}
	if i := strings.Index(hash, "@"); i >= 0 {
		hash = hash[:i]
	}
	if hash == "" {
		t.Fatalf("could not extract a hash from %q", issueRef)
	}
	return hash
}

// issueHeader returns the GitMsg header line of the commit behind an issue ref.
func issueHeader(t *testing.T, workdir, issueRef string) string {
	t.Helper()
	out, err := git.ExecGit(workdir, []string{"log", "-1", "--format=%B", refHash(t, issueRef)})
	if err != nil {
		t.Fatalf("read commit %s: %v", refHash(t, issueRef), err)
	}
	for _, line := range strings.Split(out.Stdout, "\n") {
		if strings.HasPrefix(line, "GitMsg:") {
			return line
		}
	}
	t.Fatalf("no GitMsg header in commit %s", refHash(t, issueRef))
	return ""
}

// branchTipHeader returns the GitMsg header line of the newest commit on the PM
// branch, which is where an edit lands.
func branchTipHeader(t *testing.T, workdir string) string {
	t.Helper()
	out, err := git.ExecGit(workdir, []string{"log", "-1", "--format=%B", gitmsg.GetExtBranch(workdir, "pm")})
	if err != nil {
		t.Fatalf("read branch tip: %v", err)
	}
	for _, line := range strings.Split(out.Stdout, "\n") {
		if strings.HasPrefix(line, "GitMsg:") {
			return line
		}
	}
	t.Fatal("no GitMsg header on the branch tip")
	return ""
}

// TestCreateIssueDerivesHierarchy pins the spec form for a caller that names
// only a parent: root alone at the first level (GITPM.md §1.7, where parent and
// root would be the same commit), both fields below it. A caller that skipped
// the derivation used to write parent with no root, which the next level down
// then read as "my parent is top-level" and mis-rooted.
func TestCreateIssueDerivesHierarchy(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)

	top := newIssue(t, workdir, "Top", CreateIssueOptions{})
	child := newIssue(t, workdir, "Child", CreateIssueOptions{Parent: top.ID})
	header := issueHeader(t, workdir, child.ID)
	if strings.Contains(header, "parent=") {
		t.Errorf("header = %q, want no parent field for a direct child", header)
	}
	if !strings.Contains(header, "root=\"#commit:"+refHash(t, top.ID)) {
		t.Errorf("header = %q, want root referencing the top-level issue", header)
	}

	grandchild := newIssue(t, workdir, "Grandchild", CreateIssueOptions{Parent: child.ID})
	header = issueHeader(t, workdir, grandchild.ID)
	if !strings.Contains(header, "parent=\"#commit:"+refHash(t, child.ID)) {
		t.Errorf("header = %q, want parent referencing the immediate parent", header)
	}
	if !strings.Contains(header, "root=\"#commit:"+refHash(t, top.ID)) {
		t.Errorf("header = %q, want root referencing the top-level ancestor, not the parent", header)
	}
}

// TestCreateIssueKeepsExplicitRoot leaves a caller that supplies both fields
// alone: explicit wins over derivation.
func TestCreateIssueKeepsExplicitRoot(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL

	top := newIssue(t, workdir, "Top", CreateIssueOptions{})
	child := newIssue(t, workdir, "Child", CreateIssueOptions{Parent: top.ID})
	parentRef, rootRef, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repoURL}, child.ID, "")
	if err != nil {
		t.Fatalf("DeriveHierarchy: %v", err)
	}
	grandchild := newIssue(t, workdir, "Grandchild", CreateIssueOptions{Parent: parentRef, Root: rootRef})
	header := issueHeader(t, workdir, grandchild.ID)
	if !strings.Contains(header, "root=\"#commit:"+refHash(t, top.ID)) {
		t.Errorf("header = %q, want the caller's explicit root preserved", header)
	}
}

// TestUpdateIssueRederivesHierarchy covers a move: naming a new parent without
// a root must re-derive the root rather than strand the one already on the
// issue, and clearing the parent must clear the root with it.
func TestUpdateIssueRederivesHierarchy(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)

	topA := newIssue(t, workdir, "Top A", CreateIssueOptions{})
	topB := newIssue(t, workdir, "Top B", CreateIssueOptions{})
	child := newIssue(t, workdir, "Child", CreateIssueOptions{Parent: topA.ID})

	// UpdateIssue returns the canonical issue, so the edit's own header is on
	// the branch tip rather than on the returned ID.
	moved := topB.ID
	res := UpdateIssue(gitmsg.ReadWorkspace(workdir), child.ID, UpdateIssueOptions{Parent: &moved})
	if !res.Success {
		t.Fatalf("UpdateIssue(move) failed: %s", res.Error.Message)
	}
	header := branchTipHeader(t, workdir)
	if !strings.Contains(header, "root=\"#commit:"+refHash(t, topB.ID)) {
		t.Errorf("header = %q, want root re-derived to the new parent", header)
	}
	if strings.Contains(header, refHash(t, topA.ID)) {
		t.Errorf("header = %q, still references the old parent", header)
	}

	cleared := ""
	res = UpdateIssue(gitmsg.ReadWorkspace(workdir), res.Data.ID, UpdateIssueOptions{Parent: &cleared})
	if !res.Success {
		t.Fatalf("UpdateIssue(clear) failed: %s", res.Error.Message)
	}
	header = branchTipHeader(t, workdir)
	if strings.Contains(header, "root=") || strings.Contains(header, "parent=") {
		t.Errorf("header = %q, want both hierarchy fields cleared", header)
	}
}

// TestCreateIssueRejectsUnknownParent surfaces the derivation error instead of
// writing a dangling ref.
func TestCreateIssueRejectsUnknownParent(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)

	res := CreateIssue(gitmsg.ReadWorkspace(workdir), "Orphan", "", CreateIssueOptions{Parent: "#commit:deadbeefcafe@gitmsg/pm"})
	if res.Success {
		t.Fatal("CreateIssue with an unknown parent succeeded, want INVALID_PARENT")
	}
	if res.Error.Code != "INVALID_PARENT" {
		t.Errorf("code = %q, want INVALID_PARENT", res.Error.Code)
	}
}

// TestGetLinksTo_excludesStaleSource marks the source of two links stale and expects the target's lists to drop it.
func TestGetLinksTo_excludesStaleSource(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL

	target := newIssue(t, workdir, "Target", CreateIssueOptions{})
	newIssue(t, workdir, "Source", CreateIssueOptions{Blocks: []string{target.ID}, Related: []string{target.ID}})
	before := GetIssue(gitmsg.Workspace{}, target.ID)
	if !before.Success || len(before.Data.BlockedBy) != 1 || len(before.Data.Related) != 1 {
		t.Fatalf("GetIssue() before the stale mark = %+v, want one blocker and one related issue", before)
	}

	if _, err := cache.MarkCommitsStale(repoURL, PMBranch, map[string]bool{refHash(t, target.ID): true}); err != nil {
		t.Fatalf("MarkCommitsStale() error = %v", err)
	}
	after := GetIssue(gitmsg.Workspace{}, target.ID)
	if !after.Success || len(after.Data.BlockedBy) != 0 || len(after.Data.Related) != 0 {
		t.Errorf("GetIssue() after the stale mark = %+v, want no blocker and no related issue", after.Data)
	}
}

// TestRelated_editedSourceOnce edits a linked issue twice and expects the target to list it once, under its canonical hash.
func TestRelated_editedSourceOnce(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)

	target := newIssue(t, workdir, "Target", CreateIssueOptions{})
	source := newIssue(t, workdir, "Source", CreateIssueOptions{Related: []string{target.ID}})
	labels := []Label{{Scope: "priority", Value: "high"}}
	assignees := []string{"alice@test.com"}
	for _, opts := range []UpdateIssueOptions{{Labels: &labels}, {Assignees: &assignees}} {
		if res := UpdateIssue(gitmsg.ReadWorkspace(workdir), source.ID, opts); !res.Success {
			t.Fatalf("UpdateIssue() failed: %s", res.Error.Message)
		}
	}

	got := GetIssue(gitmsg.Workspace{}, target.ID)
	if !got.Success || len(got.Data.Related) != 1 || got.Data.Related[0].Hash != refHash(t, source.ID) {
		t.Errorf("Related = %+v, want the canonical source once", got.Data.Related)
	}
}

// TestGetLinks_editWithoutLinksClearsThem pins invariant 9: an edit that carries no link field leaves the issue with no links, forward and reverse.
func TestGetLinks_editWithoutLinksClearsThem(t *testing.T) {
	setupTestDB(t)
	workdir := cloneFixture(t)

	target := newIssue(t, workdir, "Target", CreateIssueOptions{})
	source := newIssue(t, workdir, "Source", CreateIssueOptions{Related: []string{target.ID}, Blocks: []string{target.ID}})
	if res := GetIssue(gitmsg.Workspace{}, target.ID); !res.Success || len(res.Data.Related) != 1 || len(res.Data.BlockedBy) != 1 {
		t.Fatalf("GetIssue(gitmsg.Workspace{}, target) before the edit = %+v, want one related issue and one blocker", res.Data)
	}
	none := []string{}
	if res := UpdateIssue(gitmsg.ReadWorkspace(workdir), source.ID, UpdateIssueOptions{Related: &none, Blocks: &none}); !res.Success {
		t.Fatalf("UpdateIssue() failed: %s", res.Error.Message)
	}

	if res := GetIssue(gitmsg.Workspace{}, source.ID); !res.Success || len(res.Data.Related) != 0 || len(res.Data.Blocks) != 0 {
		t.Errorf("GetIssue(gitmsg.Workspace{}, source) after the edit = %+v, want no links", res.Data)
	}
	if res := GetIssue(gitmsg.Workspace{}, target.ID); !res.Success || len(res.Data.Related) != 0 || len(res.Data.BlockedBy) != 0 {
		t.Errorf("GetIssue(gitmsg.Workspace{}, target) after the edit = %+v, want no related issue and no blocker", res.Data)
	}
}

// TestGetLinks_byCommitKey checks that the links of an issue, edited or not, are found by its repository and hash, with the live row of the issue as their source.
func TestGetLinks_byCommitKey(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/links-key"
	const target, plain, edited, edit = "c1a2c3d4e5f6", "c2a2c3d4e5f6", "c3a2c3d4e5f6", "c4a2c3d4e5f6"
	processPM(t, repo, target, 0, "Target\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	processPM(t, repo, plain, 1, "Plain\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; blocks="#commit:`+target+`@gitmsg/pm"; v="0.1.0"`)
	processPM(t, repo, edited, 2, "Edited\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	processPM(t, repo, edit, 3, "Edited v2\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; related="#commit:`+target+`@gitmsg/pm"; edits="#commit:`+edited+`@gitmsg/pm"; v="0.1.0"`)
	for _, hash := range []string{plain, edited} {
		links, err := GetLinks(protocol.CommitKey{RepoURL: repo, Hash: hash})
		if err != nil || len(links) != 1 {
			t.Errorf("GetLinks(%s) = %+v, %v; want one link", hash, links, err)
			continue
		}
		if links[0].From.Hash != hash || links[0].From.Branch != PMBranch || links[0].To.Hash != target {
			t.Errorf("GetLinks(%s) link = %+v, want from the live row of the issue to the target", hash, links[0])
		}
	}
}

// TestDeriveHierarchy_cycleThroughAnotherBranchText checks that a parent whose root names the issue with another branch text is a cycle.
func TestDeriveHierarchy_cycleThroughAnotherBranchText(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/cycle-key"
	const top, child = "d1a2c3d4e5f6", "d2a2c3d4e5f6"
	processPM(t, repo, top, 0, "Top\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	processPM(t, repo, child, 1, "Child\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; root="#commit:`+top+`@main"; v="0.1.0"`)
	_, _, err := DeriveHierarchy(gitmsg.Workspace{RepoURL: repo}, "#commit:"+child+"@gitmsg/pm", "#commit:"+top+"@gitmsg/pm")
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("DeriveHierarchy(child as the parent of its root) error = %v, want a hierarchy cycle", err)
	}
}

// TestCloseIssue_retractedByAnotherBranchText checks that the close of a retracted issue that is named with another branch text, or with none, is refused as retracted.
func TestCloseIssue_retractedByAnotherBranchText(t *testing.T) {
	workdir := initWorkspace(t)
	repo := gitmsg.ReadWorkspace(workdir).RepoURL
	const issue = "e1a2c3d4e5f6"
	processPM(t, string(repo), issue, 0, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	processPM(t, string(repo), "e2a2c3d4e5f6", 1, "\n\n"+`GitMsg: ext="pm"; type="issue"; edits="#commit:`+issue+`@gitmsg/pm"; retracted="true"; v="0.1.0"`)
	for _, ref := range []string{"#commit:" + issue + "@main", string(repo + "#commit:" + issue + "@old")} {
		res := CloseIssue(gitmsg.ReadWorkspace(workdir), ref)
		if res.Success || res.Error.Code != "RETRACTED" {
			t.Errorf("CloseIssue(%s) = %+v, want RETRACTED", ref, res.Error)
		}
	}
}

// TestUpdateIssue_cycleWithAGivenRoot refuses an edit whose parent makes a hierarchy cycle also when it gives the root, with the code of the edit that gives only the parent, and writes nothing.
func TestUpdateIssue_cycleWithAGivenRoot(t *testing.T) {
	workdir := initWorkspace(t)
	top := CreateIssue(gitmsg.ReadWorkspace(workdir), "Top", "", CreateIssueOptions{})
	if !top.Success {
		t.Fatalf("CreateIssue: %s", top.Error.Message)
	}
	child := CreateIssue(gitmsg.ReadWorkspace(workdir), "Child", "", CreateIssueOptions{Parent: top.Data.ID})
	if !child.Success {
		t.Fatalf("CreateIssue child: %s", child.Error.Message)
	}
	branch := gitmsg.GetExtBranch(workdir, "pm")
	tip, _ := git.ReadRef(workdir, branch)
	parentOnly := UpdateIssue(gitmsg.ReadWorkspace(workdir), top.Data.ID, UpdateIssueOptions{Parent: &child.Data.ID})
	if parentOnly.Success {
		t.Fatalf("UpdateIssue with a parent that makes a cycle succeeded")
	}
	withRoot := UpdateIssue(gitmsg.ReadWorkspace(workdir), top.Data.ID, UpdateIssueOptions{Parent: &child.Data.ID, Root: &child.Data.ID})
	if withRoot.Success || withRoot.Error.Code != parentOnly.Error.Code {
		t.Errorf("UpdateIssue with a parent and a root that make a cycle = %+v, want %s", withRoot, parentOnly.Error.Code)
	}
	if now, _ := git.ReadRef(workdir, branch); now != tip {
		t.Error("a refused edit wrote a commit")
	}
}

// TestUpdateIssue_cycleWithARootAlone refuses an edit that gives only a root that makes a hierarchy cycle or names the issue itself, with INVALID_PARENT, and writes nothing.
func TestUpdateIssue_cycleWithARootAlone(t *testing.T) {
	workdir := initWorkspace(t)
	top := CreateIssue(gitmsg.ReadWorkspace(workdir), "Top", "", CreateIssueOptions{})
	if !top.Success {
		t.Fatalf("CreateIssue: %s", top.Error.Message)
	}
	child := CreateIssue(gitmsg.ReadWorkspace(workdir), "Child", "", CreateIssueOptions{Parent: top.Data.ID})
	if !child.Success {
		t.Fatalf("CreateIssue child: %s", child.Error.Message)
	}
	branch := gitmsg.GetExtBranch(workdir, "pm")
	tip, _ := git.ReadRef(workdir, branch)
	for _, root := range []string{child.Data.ID, top.Data.ID} {
		if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), top.Data.ID, UpdateIssueOptions{Root: &root}); r.Success || r.Error.Code != "INVALID_PARENT" {
			t.Errorf("UpdateIssue of the top issue with the root %s = %+v, want INVALID_PARENT", root, r)
		}
	}
	if now, _ := git.ReadRef(workdir, branch); now != tip {
		t.Error("a refused edit wrote a commit")
	}
}
