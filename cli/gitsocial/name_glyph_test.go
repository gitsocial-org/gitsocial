// name_glyph_test.go - Tests that a name that holds the verified glyph shows no mark in a line of the CLI
package main

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// glyphName is a name that a user gives to look like a verified person.
const glyphName = "Alice <alice@example.test> \u26bf"

// glyphRepo is the repository of the rows of the test.
const glyphRepo = protocol.RepoID("https://example.test/team/glyph")

// wantNoGlyph fails when the output of a line has the verified glyph.
func wantNoGlyph(t *testing.T, what, out string) {
	t.Helper()
	if strings.Contains(out, "\u26bf") {
		t.Errorf("%s shows the glyph of a name:\n%s", what, out)
	}
}

// TestCLI_nameWithTheGlyphShowsNoMark: the author of a milestone, a sprint and a feedback, the merger and the closer of a pull request, and the author of a commit that refers to an item, with the glyph in the name and no binding, show no glyph.
func TestCLI_nameWithTheGlyphShowsNoMark(t *testing.T) {
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	mallory := resolve.Author{Name: glyphName, Email: "mallory@example.test"}
	var out bytes.Buffer
	printMilestoneDetails(&out, pm.Milestone{ItemHead: resolve.ItemHead{ID: "m", Subject: "M", Author: mallory}})
	wantNoGlyph(t, "milestone show", out.String())
	out.Reset()
	printSprintDetails(&out, pm.Sprint{ItemHead: resolve.ItemHead{ID: "s", Subject: "S", Author: mallory}})
	wantNoGlyph(t, "sprint show", out.String())
	out.Reset()
	printFeedbackLine(&out, review.Feedback{ItemHead: resolve.ItemHead{ID: "f", Author: mallory, Timestamp: time.Unix(0, 0).UTC()}, Content: "LGTM"})
	wantNoGlyph(t, "the feedback line", out.String())
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a10000000001", RepoURL: glyphRepo, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}, {Hash: "b10000000001", RepoURL: glyphRepo, Branch: "main", AuthorName: glyphName, AuthorEmail: "mallory@example.test", Message: "Fix the crash\n\nCloses: #commit:a10000000001@gitmsg/pm", Timestamp: time.Date(2025, 6, 2, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_trailer_refs (repo_url, hash, branch, ref_repo_url, ref_hash, ref_branch, trailer_key, trailer_value) VALUES (?, 'b10000000001', 'main', ?, 'a10000000001', 'gitmsg/pm', 'Closes', '#commit:a10000000001@gitmsg/pm')`, glyphRepo, glyphRepo)
		return err
	}); err != nil {
		t.Fatalf("insert the trailer ref: %v", err)
	}
	out.Reset()
	printIssueDetails(&out, gitmsg.Workspace{}, pm.Issue{ItemHead: resolve.ItemHead{ID: string(glyphRepo) + "#commit:a10000000001@gitmsg/pm", Repository: glyphRepo, Subject: "Crash", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}})
	_, refs, ok := strings.Cut(out.String(), "Referenced by:")
	if !ok || !strings.Contains(refs, "Fix the crash") {
		t.Fatalf("issue show has no reference line:\n%s", out.String())
	}
	wantNoGlyph(t, "the reference line of issue show", refs)
	out.Reset()
	printPRDetails(&out, gitmsg.Workspace{RepoURL: glyphRepo}, review.PullRequest{ItemHead: resolve.ItemHead{ID: string(glyphRepo) + "#commit:a10000000009@gitmsg/review", Repository: glyphRepo, Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}, MergedBy: &mallory, MergedAt: time.Unix(0, 0).UTC(), ClosedBy: &mallory, ClosedAt: time.Unix(0, 0).UTC()}, false)
	if !strings.Contains(out.String(), "Merged by:") || !strings.Contains(out.String(), "Closed by:") {
		t.Fatalf("pr show has no merger or closer line:\n%s", out.String())
	}
	wantNoGlyph(t, "the merger and closer lines of pr show", out.String())
}

// TestCLI_authorWithTheGlyphShowsNoMark: memo show, the comments of an issue and the versions of pr show, of an author whose git name holds the glyph, show no glyph.
func TestCLI_authorWithTheGlyphShowsNoMark(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "Alice \u26bf")
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	memoID := createdID(t, dir, cacheDir, "memo", "create", "M", "--scope", "project", "--body", "text")
	wantNoGlyph(t, "memo show", mustRunCLI(t, dir, cacheDir, "memo", "show", memoID))
	issueID := createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "comment", issueID, "hello")
	comments := mustRunCLI(t, dir, cacheDir, "pm", "issue", "comments", issueID)
	if !strings.Contains(comments, "hello") {
		t.Fatalf("pm issue comments has no comment:\n%s", comments)
	}
	wantNoGlyph(t, "pm issue comments", comments)
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge")
	versions := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID, "--versions")
	if !strings.Contains(versions, "Versions:") {
		t.Fatalf("pr show --versions has no versions:\n%s", versions)
	}
	wantNoGlyph(t, "pr show --versions", versions)
}
