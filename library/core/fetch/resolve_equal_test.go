// resolve_equal_test.go - The cache gives the resolved state of resolve.Items for each Items case of the corpus, in each order of arrival
package fetch

import (
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// equalRepo is the repository of a case that names none.
const equalRepo = "https://example.com/team/equal"

// corpusCommit is one commit of an Items case of the corpus.
type corpusCommit struct {
	SHA     string `json:"sha"`
	Author  string `json:"author"`
	Email   string `json:"email"`
	Time    int64  `json:"time"`
	Message string `json:"message"`
}

// cacheState is the resolved state of one item as the cache holds it.
type cacheState struct {
	Message   sql.NullString
	Retracted bool
	Edited    bool
	Editor    *resolve.Author
	Labels    []string
	Actions   []string
	History   []string
}

// readItemsCases reads the Items cases of the corpus.
func readItemsCases(t *testing.T) []struct {
	Name string `json:"name"`
	In   struct {
		Repo    string         `json:"repo"`
		Commits []corpusCommit `json:"commits"`
	} `json:"in"`
} {
	t.Helper()
	raw, err := os.ReadFile("../resolve/testdata/corpus/items.json")
	if err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	var cases []struct {
		Name string `json:"name"`
		In   struct {
			Repo    string         `json:"repo"`
			Commits []corpusCommit `json:"commits"`
		} `json:"in"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse the corpus: %v", err)
	}
	return cases
}

// equalEntry parses a corpus commit into the entry the cache sees: the 12-character hash it stores, and the adopted original through resolve.Adopted.
func equalEntry(c corpusCommit) (resolve.Entry, string) {
	e := resolve.Entry{Hash: c.SHA[:12], Author: c.Author, Email: c.Email, Time: c.Time, Fields: map[string]string{}}
	branch := "gitmsg/social"
	if msg := protocol.ParseMessage(c.Message); msg != nil {
		e.Fields = msg.Header.Fields
		branch = "gitmsg/" + msg.Header.Ext
		if ref, ok := resolve.Adopted(msg.Header.Fields, msg.References); ok {
			e.AdoptedAuthor, e.AdoptedEmail, e.AdoptedTime = ref.Author, ref.Email, ref.Time
		}
	}
	return e, branch
}

// readCacheState reads the resolved state of the item of a first version and its versions back from the cache.
func readCacheState(t *testing.T, repo, branch string, versions []string) cacheState {
	t.Helper()
	state, err := cache.QueryLocked(func(db *sql.DB) (cacheState, error) {
		var s cacheState
		var editorName, editorEmail sql.NullString
		if err := db.QueryRow(`SELECT resolved_message, is_retracted, has_edits, resolved_editor_name, resolved_editor_email FROM core_commits
			WHERE repo_url = ? AND hash = ? AND branch = ?`, repo, versions[0], branch).Scan(&s.Message, &s.Retracted, &s.Edited, &editorName, &editorEmail); err != nil {
			return s, err
		}
		if editorName.Valid || editorEmail.Valid {
			s.Editor = &resolve.Author{Name: editorName.String, Email: editorEmail.String}
		}
		rows, err := db.Query(`SELECT label FROM core_labels WHERE repo_url = ? AND hash = ? AND branch = ? ORDER BY label`, repo, versions[0], branch)
		if err != nil {
			return s, err
		}
		defer rows.Close()
		s.Labels = []string{}
		for rows.Next() {
			var label string
			if err := rows.Scan(&label); err != nil {
				return s, err
			}
			s.Labels = append(s.Labels, label)
		}
		for _, hash := range versions {
			var action string
			if err := db.QueryRow(`SELECT COALESCE(action, '') FROM core_commits WHERE repo_url = ? AND hash = ? LIMIT 1`, repo, hash).Scan(&action); err != nil {
				return s, err
			}
			s.Actions = append(s.Actions, action)
		}
		return s, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the cache: %v", err)
	}
	history, err := cache.GetVersionHistory(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: versions[0]})
	if err != nil {
		t.Fatalf("GetVersionHistory() error = %v", err)
	}
	for _, v := range slices.Backward(history) {
		state.History = append(state.History, v.Edit.Hash)
	}
	return state
}

// TestCacheEqualsResolve_core: for each Items case of the corpus, in each order of testutil.ArrivalOrders, the cache holds the resolved message, flags, labels, editor, actions and version order of resolve.Items, but not the display author and time.
func TestCacheEqualsResolve_core(t *testing.T) {
	for _, c := range readItemsCases(t) {
		repo := protocol.NormalizeURL(c.In.Repo)
		if repo == "" {
			repo = equalRepo
		}
		entries := make([]resolve.Entry, len(c.In.Commits))
		branches := make([]string, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i], branches[i] = equalEntry(commit)
		}
		items := resolve.Items(entries, repo)
		times := make([]int64, len(entries))
		for i, e := range entries {
			times[i] = e.Time
		}
		for _, order := range testutil.ArrivalOrders {
			t.Run(c.Name+"/"+order, func(t *testing.T) {
				testutil.OpenTempCache(t, sharedCacheDir)
				for _, batch := range testutil.ArrivalBatches(order, times, branches) {
					commits := make([]git.Commit, 0, len(batch))
					for _, i := range batch {
						commit := c.In.Commits[i]
						commits = append(commits, git.Commit{Hash: entries[i].Hash, Author: commit.Author, Email: commit.Email, Message: commit.Message, Timestamp: time.Unix(commit.Time, 0)})
					}
					if _, err := ProcessCommits("", commits, repo, branches[batch[0]], nil); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				for _, it := range items {
					first, last := entries[it.Versions[0]], entries[it.Versions[len(it.Versions)-1]]
					hashes := make([]string, len(it.Versions))
					for i, v := range it.Versions {
						hashes[i] = entries[v].Hash
					}
					got := readCacheState(t, string(repo), branches[it.Versions[0]], hashes)
					want := cacheState{Retracted: it.Retracted, Edited: it.Edited, Labels: resolve.Labels(it.Fields["labels"]), Actions: it.Actions, History: hashes[1:]}
					slices.Sort(want.Labels)
					if it.Edited {
						want.Message = sql.NullString{String: c.In.Commits[it.Versions[len(it.Versions)-1]].Message, Valid: true}
						if editor, ok := resolve.Editor(first, last); ok {
							want.Editor = &editor
						}
					}
					if len(want.History) == 0 {
						want.History = nil
					}
					if gotJSON, wantJSON := mustJSON(t, got), mustJSON(t, want); gotJSON != wantJSON {
						t.Errorf("item %s:\ncache   %s\nresolve %s", first.Hash, gotJSON, wantJSON)
					}
				}
			})
		}
	}
}

// mustJSON returns a value as JSON for a comparison.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}
