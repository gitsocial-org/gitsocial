// refkey_stores_test.go - Tests that each store of a pm reference gives the columns of resolve.RefKey
package pm

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const refKeyFork = "https://example.com/team/fork"

// refKeyFields are the reference fields of a pm message, each with a hint that ParseRef refuses but root.
const refKeyFields = `milestone="#commit:aaaa00000001@feature+x"; sprint="` + refKeyFork + `#commit:aaaa00000002@feature+x"; parent="#commit:aaaa00000003@feature+x"; root="#commit:aaaa00000004"; blocks="#commit:aaaa00000005@feature+x"; related="` + refKeyFork + `#commit:aaaa00000006@feature+x,#commit:aaaa00000007@main"`

// storedPMRefs reads the reference columns and the links of a pm item row, one line each.
func storedPMRefs(t *testing.T, repo, hash string) string {
	t.Helper()
	got, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var lines []string
		var m, s, p, r string
		if err := db.QueryRow(`SELECT COALESCE(milestone_repo_url,'')||' '||COALESCE(milestone_hash,'')||' '||COALESCE(milestone_branch,''),
			COALESCE(sprint_repo_url,'')||' '||COALESCE(sprint_hash,'')||' '||COALESCE(sprint_branch,''),
			COALESCE(parent_repo_url,'')||' '||COALESCE(parent_hash,'')||' '||COALESCE(parent_branch,''),
			COALESCE(root_repo_url,'')||' '||COALESCE(root_hash,'')||' '||COALESCE(root_branch,'')
			FROM pm_items WHERE repo_url = ? AND hash = ?`, repo, hash).Scan(&m, &s, &p, &r); err != nil {
			return "", err
		}
		lines = append(lines, "milestone "+m, "sprint "+s, "parent "+p, "root "+r)
		rows, err := db.Query(`SELECT link_type||' '||to_repo_url||' '||to_hash||' '||to_branch FROM pm_links WHERE from_repo_url = ? AND from_hash = ? ORDER BY link_type, to_hash`, repo, hash)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				return "", err
			}
			lines = append(lines, l)
		}
		return strings.Join(lines, "\n"), rows.Err()
	})
	if err != nil {
		t.Fatalf("read the references of %s: %v", hash, err)
	}
	return got
}

// wantPMRefs is the stored form of refKeyFields for a message of repo on branch.
func wantPMRefs(repo, branch string) string {
	return strings.Join([]string{
		"milestone " + repo + " aaaa00000001 feature+x",
		"sprint " + refKeyFork + " aaaa00000002 feature+x",
		"parent " + repo + " aaaa00000003 feature+x",
		"root " + repo + " aaaa00000004 " + branch,
		"blocks " + repo + " aaaa00000005 feature+x",
		"related " + refKeyFork + " aaaa00000006 feature+x",
		"related " + repo + " aaaa00000007 main",
	}, "\n")
}

// TestPMStores_refKey checks that the fetch and the local write of a pm item store each reference field and each link with the columns of resolve.RefKey, a hint that ParseRef refuses included.
func TestPMStores_refKey(t *testing.T) {
	t.Run("fetch", func(t *testing.T) {
		setupTestDB(t)
		const hash = "f0a2c3d4e5f6"
		content := "Refs\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; " + refKeyFields + "; v=\"0.1.0\""
		insertTestCommit(t, hash, content)
		processPMCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, protocol.ParseMessage(content), pmSyncTestRepoURL, pmSyncTestBranch)
		if got, want := storedPMRefs(t, pmSyncTestRepoURL, hash), wantPMRefs(pmSyncTestRepoURL, pmSyncTestBranch); got != want {
			t.Errorf("stored references:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("local write", func(t *testing.T) {
		workdir := initWorkspace(t)
		ws := gitmsg.ReadWorkspace(workdir)
		hash, err := git.CreateCommitOnBranch(workdir, git.BranchCommit{Branch: PMBranch, Message: "Refs\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; " + refKeyFields + "; v=\"0.1.0\"", Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch: %v", err)
		}
		if err := cacheIssueFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: PMBranch}, git.Unsigned); err != nil {
			t.Fatalf("cacheIssueFromCommit: %v", err)
		}
		if got, want := storedPMRefs(t, string(ws.RepoURL), hash), wantPMRefs(string(ws.RepoURL), PMBranch); got != want {
			t.Errorf("stored references:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("version links", func(t *testing.T) {
		got := ParseRefList("#commit:aaaa00000005@feature+x, "+refKeyFork+"#commit:aaaa00000006", pmSyncTestRepoURL, pmSyncTestBranch)
		want := []protocol.ResolvedRef{{RepoURL: pmSyncTestRepoURL, Hash: "aaaa00000005", Branch: "feature+x"}, {RepoURL: refKeyFork, Hash: "aaaa00000006", Branch: pmSyncTestBranch}}
		if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("ParseRefList() = %+v, want %+v", got, want)
		}
	})
}
