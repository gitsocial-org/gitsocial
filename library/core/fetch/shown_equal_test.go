// shown_equal_test.go - The shown and the actor columns of the cache give resolve.DisplayAuthor and DisplayTime for each display case of the corpus
package fetch

import (
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// shownCase is one commit of a display case with its name.
type shownCase struct {
	name    string
	commit  corpusCommit
	virtual bool
}

// readShownCases reads the cases of display_author.json and display_time.json, with an origin name that has no email and a virtual row.
func readShownCases(t *testing.T) []shownCase {
	t.Helper()
	extra := corpusCommit{SHA: "eeee000000000000000000000000000000000000", Author: "Importer", Email: "import@example.com", Time: 1750000000,
		Message: "Hi\n\nGitMsg: ext=\"pm\"; type=\"issue\"; origin-author-name=\"Alice\"; v=\"0.1.0\""}
	virtual := corpusCommit{SHA: "eeee100000000000000000000000000000000000", Author: "Ada", Email: "ada@example.com", Time: 1750000000, Message: "a quoted post"}
	out := make([]shownCase, 0, 64)
	out = append(out, shownCase{name: "an origin name with no origin email", commit: extra}, shownCase{name: "a virtual row", commit: virtual, virtual: true})
	for _, file := range []string{"display_author.json", "display_time.json"} {
		raw, err := os.ReadFile("../resolve/testdata/corpus/" + file)
		if err != nil {
			t.Fatalf("read the corpus: %v", err)
		}
		var cases []struct {
			Name string `json:"name"`
			In   struct {
				Commit corpusCommit `json:"commit"`
			} `json:"in"`
		}
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatalf("parse the corpus: %v", err)
		}
		for _, c := range cases {
			out = append(out, shownCase{name: file + "/" + c.Name, commit: c.In.Commit})
		}
	}
	return out
}

// storeShownCase writes the commit of a case into a new cache, through the fetch or as a virtual row, and returns its entry.
func storeShownCase(t *testing.T, c shownCase) resolve.Entry {
	t.Helper()
	testutil.OpenTempCache(t, sharedCacheDir)
	e, branch := equalEntry(c.commit)
	if c.virtual {
		err := cache.ExecLocked(func(db *sql.DB) error {
			_, err := cache.UpsertVirtualCommit(db, cache.VirtualCommit{RepoURL: equalRepo, Hash: e.Hash, Branch: branch, AuthorName: c.commit.Author, AuthorEmail: c.commit.Email, Message: c.commit.Message, Timestamp: time.Unix(c.commit.Time, 0)})
			return err
		})
		if err != nil {
			t.Fatalf("UpsertVirtualCommit() error = %v", err)
		}
		return e
	}
	gc := git.Commit{Hash: e.Hash, Author: c.commit.Author, Email: c.commit.Email, Message: c.commit.Message, Timestamp: time.Unix(c.commit.Time, 0)}
	if _, err := ProcessCommits("", []git.Commit{gc}, protocol.RepoID(equalRepo), branch, nil); err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	return e
}

// readAuthorColumns reads a name, an email and a time column of the row of a hash.
func readAuthorColumns(t *testing.T, hash, name, email, timestamp string) (resolve.Author, string) {
	t.Helper()
	var a resolve.Author
	var ts string
	if err := cache.ExecLocked(func(db *sql.DB) error {
		return db.QueryRow(`SELECT `+name+`, `+email+`, `+timestamp+` FROM core_commits WHERE hash = ?`, hash).Scan(&a.Name, &a.Email, &ts)
	}); err != nil {
		t.Fatalf("read the row: %v", err)
	}
	return a, ts
}

// shownTime is the text of a Unix time in the form of the cache.
func shownTime(unix int64) string {
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

// TestCacheEqualsResolve_shownAuthorAndTime: the effective columns of each row are resolve.DisplayAuthor and DisplayTime of its message.
func TestCacheEqualsResolve_shownAuthorAndTime(t *testing.T) {
	for _, c := range readShownCases(t) {
		t.Run(c.name, func(t *testing.T) {
			e := storeShownCase(t, c)
			got, ts := readAuthorColumns(t, e.Hash, "effective_author_name", "effective_author_email", "effective_timestamp")
			want, wantTS := resolve.DisplayAuthor(e), shownTime(resolve.DisplayTime(e))
			if got != want || ts != wantTS {
				t.Errorf("cache %q <%s> %s, resolve %q <%s> %s", got.Name, got.Email, ts, want.Name, want.Email, wantTS)
			}
		})
	}
}

// TestCacheEqualsResolve_actor: the actor columns of each row are resolve.DisplayAuthor and DisplayTime of its message with no adopted original.
func TestCacheEqualsResolve_actor(t *testing.T) {
	for _, c := range readShownCases(t) {
		t.Run(c.name, func(t *testing.T) {
			e := storeShownCase(t, c)
			got, ts := readAuthorColumns(t, e.Hash, "actor_author_name", "actor_author_email", "actor_timestamp")
			e.AdoptedAuthor, e.AdoptedEmail, e.AdoptedTime = "", "", ""
			want, wantTS := resolve.DisplayAuthor(e), shownTime(resolve.DisplayTime(e))
			if got != want || ts != wantTS {
				t.Errorf("cache %q <%s> %s, rule %q <%s> %s", got.Name, got.Email, ts, want.Name, want.Email, wantTS)
			}
		})
	}
}

// TestShownAuthor_equalsTheColumns: cache.ShownAuthor and cache.ActorAuthor of a commit with no row, the readers of the fall of resolveItem and of social log, give the shown and the actor columns of the row that the commit makes.
func TestShownAuthor_equalsTheColumns(t *testing.T) {
	for _, c := range readShownCases(t) {
		t.Run(c.name, func(t *testing.T) {
			e := storeShownCase(t, c)
			commit := cache.Commit{AuthorName: c.commit.Author, AuthorEmail: c.commit.Email, Message: c.commit.Message, Timestamp: time.Unix(c.commit.Time, 0)}
			for _, check := range []struct {
				columns [3]string
				read    func(cache.Commit) (resolve.Author, time.Time)
			}{
				{[3]string{"effective_author_name", "effective_author_email", "effective_timestamp"}, cache.ShownAuthor},
				{[3]string{"actor_author_name", "actor_author_email", "actor_timestamp"}, cache.ActorAuthor},
			} {
				want, wantTS := readAuthorColumns(t, e.Hash, check.columns[0], check.columns[1], check.columns[2])
				got, at := check.read(commit)
				if got != want || at.UTC().Format(time.RFC3339) != wantTS {
					t.Errorf("%s: %q <%s> %s, row %q <%s> %s", check.columns[0], got.Name, got.Email, at.UTC().Format(time.RFC3339), want.Name, want.Email, wantTS)
				}
			}
		})
	}
}
