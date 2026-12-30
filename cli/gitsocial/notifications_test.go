// notifications_test.go - Tests for notification formatting
package main

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// TestFormatNotification_divergedBranchNamesTheBranch checks the CLI line names the branch and its state.
func TestFormatNotification_divergedBranchNamesTheBranch(t *testing.T) {
	t.Parallel()
	out := formatNotification(gitmsg.Workspace{Now: time.Now()}, notifications.Notification{
		RepoURL:   "https://github.com/user/repo",
		Branch:    "gitmsg/social",
		Type:      "branch-diverged",
		Source:    "gitmsg-divergence",
		Item:      notifications.DivergenceNotification{Branch: "gitmsg/social"},
		Timestamp: time.Now(),
		Phrase:    "The branch gitmsg/social diverged from its remote",
	})

	if !strings.Contains(out, "[branch-diverged]") {
		t.Errorf("output missing the type label:\n%s", out)
	}
	if !strings.Contains(out, "gitmsg/social diverged from its remote") {
		t.Errorf("output missing the branch and its state:\n%s", out)
	}
}

// TestFormatNotification_everyType checks that each type prints its label, its title, its line 1, its context and its id, and no control character of a remote text.
func TestFormatNotification_everyType(t *testing.T) {
	t.Parallel()
	const repoURL = "https://github.com/user/repo"
	types := []string{"mention", "reference", "edit", "comment", "repost", "quote", "follow", "issue-assigned", "issue-closed", "issue-reopened",
		"fork-issue", "fork-pr", "review-requested", "feedback", "approved", "changes-requested", "pr-merged", "pr-closed", "pr-ready",
		"head-advanced", "base-advanced", "head-deleted", "base-deleted", "new-release", "memo-comment", "inherited-policy", "branch-diverged", "activity"}
	for _, typ := range types {
		n := notifications.Notification{RepoURL: repoURL, Hash: "abc123456789", Type: typ, Actor: resolve.Author{Name: "Bob\x1b[2J"},
			Subject: "The \x1b]0;subject\x07item", Excerpt: "A\u202e line\nsecond line", Glyph: "↩", Timestamp: time.Now()}
		switch typ {
		case "follow":
			n.Hash = "follow"
		case "edit":
			n.Item = notifications.EditNotification{Canonical: protocol.ResolvedRef{RepoURL: repoURL, Hash: "def123456789"}}
		case "head-advanced", "base-advanced", "head-deleted", "base-deleted", "branch-diverged":
			n.Condition = true
			n.Item = review.ReviewNotification{Content: "#branch:feature\x1b[31m: aaa → bbb"}
		}
		out := formatNotification(gitmsg.Workspace{Now: time.Now()}, n)
		title, body := notifications.MessageText(n)
		if !strings.HasPrefix(out, "["+typ+"] [unread] "+title+" · ") {
			t.Errorf("%s: output does not start with the label and the title %q:\n%s", typ, title, out)
		}
		for _, line := range strings.Split(body, "\n") {
			if line != "" && !strings.Contains(out, "\n  "+line+"\n") {
				t.Errorf("%s: output is missing the body line %q:\n%s", typ, line, out)
			}
		}
		if typ != "follow" && !strings.Contains(out, "item · user/repo\n") {
			t.Errorf("%s: output is missing the context:\n%s", typ, out)
		}
		if id := "  id: " + notificationID(n); n.Condition == strings.Contains(out, id) {
			t.Errorf("%s: id line present = %v, want it for an event only:\n%s", typ, !n.Condition, out)
		}
		if strings.ContainsAny(out, "\x1b\x07\u202e") || strings.Contains(out, "second line") {
			t.Errorf("%s: output holds a control character or a second line of a remote text:\n%q", typ, out)
		}
	}
	edit := formatNotification(gitmsg.Workspace{Now: time.Now()}, notifications.Notification{RepoURL: repoURL, Hash: "abc123456789", Type: "edit", Item: notifications.EditNotification{Canonical: protocol.ResolvedRef{RepoURL: repoURL, Hash: "def123456789"}}})
	if !strings.Contains(edit, "  item: "+repoURL+"#commit:def123456789") {
		t.Errorf("an edit does not name its item:\n%s", edit)
	}
	branch := formatNotification(gitmsg.Workspace{Now: time.Now()}, notifications.Notification{RepoURL: repoURL, Type: "head-advanced", Condition: true, Item: review.ReviewNotification{Content: "#branch:feature: aaa → bbb"}})
	if !strings.Contains(branch, "  #branch:feature: aaa → bbb") {
		t.Errorf("a branch condition does not name the branch and the tips:\n%s", branch)
	}
}

// TestNotificationKey_roundTrip checks that the id that the list prints is the id that read and unread take, with no branch.
func TestNotificationKey_roundTrip(t *testing.T) {
	for _, n := range []notifications.Notification{
		{RepoURL: "https://github.com/a/b", Hash: "abc123456789"},
		{RepoURL: "https://github.com/a/b", Hash: "follow"},
	} {
		repoURL, hash, ok := notificationKey(notificationID(n))
		if !ok || repoURL != n.RepoURL || hash != n.Hash {
			t.Errorf("notificationKey(%q) = %q, %q, %v, want the key of the event", notificationID(n), repoURL, hash, ok)
		}
	}
	for _, id := range []string{"#commit:abc123456789", "#follow", "https://github.com/a/b#branch:main", "abc123456789"} {
		if _, _, ok := notificationKey(id); ok {
			t.Errorf("notificationKey(%q) is valid, want an error for an id with no repository or no commit", id)
		}
	}
}

// TestNotificationsRead_idOfAnIdentity: read and unread mark the event of the identity of a typed repository, and refuse an id whose repository has no identity with the usage exit code and no state row.
func TestNotificationsRead_idOfAnIdentity(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, verb := range []string{"read", "unread"} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, "notifications", verb, "ftp://host.example/x#follow"); code != ExitInvalidArgs {
			t.Errorf("notifications %s of an id with no identity: exit %d, want %d\n%s%s", verb, code, ExitInvalidArgs, stdout, stderr)
		}
	}
	if rows := notificationStateRepos(t, cacheDir); len(rows) != 0 {
		t.Fatalf("the state rows after a refused id = %v, want none", rows)
	}
	mustRunCLI(t, dir, cacheDir, "notifications", "read", "https://GitHub.com/a/b.git#follow")
	if rows := notificationStateRepos(t, cacheDir); len(rows) != 1 || rows[0] != "https://github.com/a/b" {
		t.Errorf("the state rows after a read of a typed URL = %v, want the identity https://github.com/a/b", rows)
	}
}

// notificationStateRepos returns the repository of each row of core_notification_state.
func notificationStateRepos(t *testing.T, cacheDir string) []string {
	t.Helper()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer cache.Reset()
	repos, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT repo_url FROM core_notification_state`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var repo string
			if err := rows.Scan(&repo); err != nil {
				return nil, err
			}
			out = append(out, repo)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read core_notification_state: %v", err)
	}
	return repos
}

// TestNotificationsLevel_setAndList checks that the command sets the level of the workspace and of a repository, prints them, and removes one with default.
func TestNotificationsLevel_setAndList(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	const other = "https://github.com/test/other-repo"
	run := func(args ...string) string {
		t.Helper()
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"notifications", "level"}, args...)...)
		if code != 0 {
			t.Fatalf("notifications level %v: exit %d\n%s%s", args, code, stdout, stderr)
		}
		return stdout
	}
	if out := run(); !strings.Contains(out, "No notification levels.") {
		t.Errorf("levels before a set = %q, want none", out)
	}
	run("all")
	run(other, "off")
	out := run()
	if !strings.Contains(out, "https://github.com/test/cli-repo  all since ") || !strings.Contains(out, other+"  off") {
		t.Errorf("levels = %q, want the workspace at all with its set time and the other repository at off", out)
	}
	if out := run(other); strings.TrimSpace(out) != other+"  off" {
		t.Errorf("level of one repository = %q, want off", out)
	}
	if err := settings.WriteNotificationLevel(other, settings.LevelAll, time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatalf("write the level: %v", err)
	}
	if out := run(other, "all"); !strings.Contains(out, "all since 2020-01-02T03:04:05Z") {
		t.Errorf("a second set of all = %q, want the first set time", out)
	}
	run(other, "default")
	if out := run(); strings.Contains(out, other) {
		t.Errorf("levels after default = %q, want the entry removed", out)
	}
	if _, _, code := runInProcess(t, dir, cacheDir, "notifications", "level", other, "loud"); code != ExitInvalidArgs {
		t.Errorf("an invalid level gave exit %d, want %d", code, ExitInvalidArgs)
	}
}

// TestNotificationsLevel_forkTakesTheWorkspaceLevel checks that a registered fork with no level prints the level of the workspace.
func TestNotificationsLevel_forkTakesTheWorkspaceLevel(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	const fork = "https://github.com/fork/cli-repo"
	if err := gitmsg.AddFork(dir, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	if _, stderr, code := runInProcess(t, dir, cacheDir, "notifications", "level", "all"); code != 0 {
		t.Fatalf("notifications level all: exit %d\n%s", code, stderr)
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "notifications", "level", fork)
	if code != 0 {
		t.Fatalf("notifications level %s: exit %d\n%s", fork, code, stderr)
	}
	if !strings.HasPrefix(strings.TrimSpace(stdout), fork+"  all") {
		t.Errorf("level of the fork = %q, want the level all of the workspace", stdout)
	}
}

// TestFormatNotification_timeOfTheValue: the relative time of a notification counts from ws.Now, not from the clock.
func TestFormatNotification_timeOfTheValue(t *testing.T) {
	t.Parallel()
	now := time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)
	out := formatNotification(gitmsg.Workspace{Now: now}, notifications.Notification{RepoURL: "https://github.com/user/repo", Type: "mention", Timestamp: now.Add(-2 * time.Hour)})
	if !strings.Contains(out, "2 hours ago") {
		t.Errorf("output has no time of the value:\n%s", out)
	}
}
