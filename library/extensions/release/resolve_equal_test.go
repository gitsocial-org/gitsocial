// resolve_equal_test.go - The release readers give the releases, the prerelease flags and the latest release of resolve for each release case of the corpus, in each order of arrival
package release

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// equalCase is one case of the corpus that starts from messages.
type equalCase struct {
	Name string `json:"name"`
	In   struct {
		Commits []struct {
			SHA     string `json:"sha"`
			Author  string `json:"author"`
			Email   string `json:"email"`
			Time    int64  `json:"time"`
			Message string `json:"message"`
		} `json:"commits"`
	} `json:"in"`
}

// equalReleases is what a reader gives: the tag, the version and the prerelease flag of each release by hash, and the hash of the latest.
type equalReleases struct {
	Releases map[string]string
	Latest   string
}

// latestOf names the hash of the latest of releases by resolve.LatestRelease, "" for none.
func latestOf(releases []resolve.ReleaseVersion) string {
	if i := resolve.LatestRelease(releases); i >= 0 {
		return releases[i].Hash
	}
	return ""
}

// readEqualReleases reads the releases of a repository through GetReleases and checks that CountReleases agrees.
func readEqualReleases(t *testing.T, repo string) equalReleases {
	t.Helper()
	res := GetReleases(gitmsg.Workspace{}, protocol.RepoID(repo), "", "", 0)
	if !res.Success {
		t.Fatalf("GetReleases() failed: %s", res.Error.Message)
	}
	if n, err := CountReleases(protocol.RepoID(repo), ""); err != nil || n != len(res.Data) {
		t.Errorf("CountReleases() = %d, %v, GetReleases gives %d", n, err, len(res.Data))
	}
	out := equalReleases{Releases: map[string]string{}}
	versions := make([]resolve.ReleaseVersion, 0, len(res.Data))
	for _, r := range res.Data {
		hash := protocol.ParseRef(r.ID).Value
		out.Releases[hash] = fmt.Sprintf("%s %s %v", r.Tag, r.Version, r.Prerelease)
		versions = append(versions, resolve.ReleaseVersion{Version: r.Version, Prerelease: r.Prerelease, Time: r.Timestamp.Unix(), Hash: hash})
	}
	out.Latest = latestOf(versions)
	return out
}

// resolveEqualReleases returns what resolve gives for the releases of the entries of a case.
func resolveEqualReleases(entries []resolve.Entry, repo string) equalReleases {
	out := equalReleases{Releases: map[string]string{}}
	var versions []resolve.ReleaseVersion
	for _, it := range resolve.Items(entries, protocol.RepoID(repo)) {
		first := entries[it.Versions[0]]
		if first.Ext != "release" || resolve.ItemType(first.Ext, it.Fields["type"]) != "release" {
			continue
		}
		v := resolve.ReleaseVersion{Version: it.Fields["version"], Prerelease: it.Fields["prerelease"] == "true", Retracted: it.Retracted, Time: resolve.DisplayTime(first), Hash: first.Hash}
		versions = append(versions, v)
		if !it.Retracted {
			out.Releases[first.Hash] = fmt.Sprintf("%s %s %v", it.Fields["tag"], v.Version, v.Prerelease)
		}
	}
	out.Latest = latestOf(versions)
	return out
}

// TestCacheEqualsResolve_release: for each release case of items.json, in each order of testutil.ArrivalOrders through the fetch path with the release processors, GetReleases gives the releases of resolve.ItemType with the tag, the version and the prerelease flag of resolve.Items, and the latest of resolve.LatestRelease.
func TestCacheEqualsResolve_release(t *testing.T) {
	raw, err := os.ReadFile("../../core/resolve/testdata/corpus/items.json")
	if err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	var cases []equalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse the corpus: %v", err)
	}
	const repo = "https://example.com/acme/release-equal"
	ran := 0
	for _, c := range cases {
		if !strings.HasPrefix(c.Name, "release: ") {
			continue
		}
		ran++
		entries := make([]resolve.Entry, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i] = resolve.Entry{Hash: commit.SHA[:12], Author: commit.Author, Email: commit.Email, Time: commit.Time, Fields: map[string]string{}}
			if msg := protocol.ParseMessage(commit.Message); msg != nil {
				entries[i].Ext, entries[i].Fields = msg.Header.Ext, msg.Header.Fields
			}
		}
		want := resolveEqualReleases(entries, repo)
		times, branches := make([]int64, len(entries)), make([]string, len(entries))
		for i, e := range entries {
			times[i], branches[i] = e.Time, ReleaseBranch
		}
		for _, order := range testutil.ArrivalOrders {
			t.Run(c.Name+"/"+order, func(t *testing.T) {
				setupTestDB(t)
				for _, batch := range testutil.ArrivalBatches(order, times, branches) {
					commits := make([]git.Commit, 0, len(batch))
					for _, i := range batch {
						commit := c.In.Commits[i]
						commits = append(commits, git.Commit{Hash: entries[i].Hash, Author: commit.Author, Email: commit.Email, Message: commit.Message, Timestamp: time.Unix(commit.Time, 0)})
					}
					if _, err := fetch.ProcessCommits("", commits, repo, ReleaseBranch, Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if got, wantText := fmt.Sprintf("%+v", readEqualReleases(t, repo)), fmt.Sprintf("%+v", want); got != wantText {
					t.Errorf("\ncache   %s\nresolve %s", got, wantText)
				}
			})
		}
	}
	if ran == 0 {
		t.Fatal("no release case in items.json")
	}
}
