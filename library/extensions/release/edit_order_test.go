// edit_order_test.go - The canonical row of a release holds its latest version after one fetch batch in each order
package release

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestProcessCommits_editBeforeItsOriginal checks that one batch with a release and its two edits, in each order and the newest first as git log gives it, leaves the release_items row of the release with the columns of the latest edit.
func TestProcessCommits_editBeforeItsOriginal(t *testing.T) {
	const original, edits = "a10000000000", `edits="#commit:a10000000000@gitmsg/release"; `
	versions := []git.Commit{
		{Hash: original, Message: `v1` + "\n\n" + `GitMsg: ext="release"; type="release"; tag="v1.0.0"; version="1.0.0"; prerelease="true"; v="0.1.0"`},
		{Hash: "e10000000000", Message: `v1` + "\n\n" + `GitMsg: ext="release"; type="release"; ` + edits + `tag="v1.0.0"; version="1.0.0"; v="0.1.0"`},
		{Hash: "e20000000000", Message: `v1` + "\n\n" + `GitMsg: ext="release"; type="release"; ` + edits + `tag="v1.0.1"; version="1.0.1"; artifacts="app.tgz"; v="0.1.0"`},
	}
	for i := range versions {
		versions[i].Author, versions[i].Email, versions[i].Timestamp = "Ada", "ada@example.com", time.Unix(int64(1750001000+10*i), 0)
	}
	for _, order := range [][]int{{2, 1, 0}, {0, 1, 2}, {1, 0, 2}, {0, 2, 1}, {2, 0, 1}, {1, 2, 0}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			setupTestDB(t)
			batch := []git.Commit{versions[order[0]], versions[order[1]], versions[order[2]]}
			if _, err := fetch.ProcessCommits("", batch, relSyncTestRepoURL, ReleaseBranch, Processors()); err != nil {
				t.Fatalf("ProcessCommits() error = %v", err)
			}
			if _, err := cache.ReconcileVersions(); err != nil {
				t.Fatalf("ReconcileVersions() error = %v", err)
			}
			got, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
				var tag, version, artifacts string
				var prerelease int
				err := db.QueryRow(`SELECT COALESCE(tag, ''), COALESCE(version, ''), prerelease, COALESCE(artifacts, '')
					FROM release_items WHERE repo_url = ? AND hash = ?`, relSyncTestRepoURL, original).Scan(&tag, &version, &prerelease, &artifacts)
				return fmt.Sprint(tag, " ", version, " ", prerelease, " ", artifacts), err
			})
			if want := "v1.0.1 1.0.1 0 app.tgz"; err != nil || got != want {
				t.Errorf("the row of the release = %q (%v), want %q", got, err, want)
			}
			if list := GetReleases(gitmsg.Workspace{}, protocol.RepoID(relSyncTestRepoURL), "", "", 0); !list.Success || len(list.Data) != 1 || list.Data[0].Version != "1.0.1" || list.Data[0].Prerelease {
				t.Errorf("the release list has %d rows, want one release 1.0.1 that is no prerelease", len(list.Data))
			}
		})
	}
}
