// fetch_wait_test.go - The fetch of the TUI and the remotes that wait
package tui

import (
	"path/filepath"
	"testing"
	"time"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// TestTUIFetch_manualAsksEachRemote: the automatic fetch does not ask a member and a fork that wait, and a fetch that the user starts asks both.
func TestTUIFetch_manualAsksEachRemote(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, args := range [][]string{{"config", "user.email", "t@t.com"}, {"config", "user.name", "T"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		if _, err := git.ExecGit(workdir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	member, fork := filepath.Join(t.TempDir(), "member"), filepath.Join(t.TempDir(), "fork")
	ws := gitmsg.ReadWorkspace(workdir)
	if r := social.CreateList(ws, "team", "team"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if r, _ := social.AddRepositoryToList(ws, "team", member, "main", false); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if err := gitmsg.AddFork(workdir, fork); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{member, fork} {
		for _, age := range []time.Duration{48 * time.Hour, time.Hour} {
			if err := cache.RecordNoAnswer(protocol.NormalizeURL(address), "gone", time.Now().Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := NewModel(workdir, t.TempDir())
	for _, row := range []struct {
		auto   bool
		errors int
	}{{true, 0}, {false, 2}} {
		msg, ok := m.startFetchWithMode(false, row.auto)().(tuisocial.FetchCompletedMsg)
		if !ok || msg.Err != nil || len(msg.Stats.Errors) != row.errors {
			t.Errorf("fetch with auto = %v: %+v, want %d errors", row.auto, msg, row.errors)
		}
	}
}

// TestAutoFetch_logsTheSameErrorAfterAWait: an automatic fetch logs the error of a remote, a fetch in which the remote waits logs nothing, and the try after the wait logs the same error again.
func TestAutoFetch_logsTheSameErrorAfterAWait(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	const repo = protocol.RepoID("https://example.com/team/gone")
	failed := fetch.Stats{Errors: []fetch.Error{{Repository: repo, Error: "no answer"}}}
	waiting := fetch.Stats{Waiting: map[protocol.RepoID]cache.NoAnswer{repo: {Count: 2, Error: "no answer"}}}
	m := NewModel(workdir, t.TempDir())
	for i, step := range []struct {
		stats fetch.Stats
		logs  int
	}{{failed, 1}, {waiting, 1}, {failed, 2}} {
		m.Update(tuisocial.FetchCompletedMsg{Auto: true, Stats: step.stats})
		if got := m.host.State().ErrorLogCount(); got != step.logs {
			t.Errorf("step %d: log entries = %d, want %d", i, got, step.logs)
		}
	}
}

// TestFetchCompleted_waitingIsNoError: a fetch with a remote that waits and no error shows no count of errors and adds no line to the log, and with one error the count is one.
func TestFetchCompleted_waitingIsNoError(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	waiting := map[protocol.RepoID]cache.NoAnswer{"https://example.com/team/gone": {Count: 2, Error: "gone"}}
	failed := []fetch.Error{{Repository: "https://example.com/team/fork", Error: "access denied"}}
	for _, row := range []struct {
		stats   fetch.Stats
		message string
		logs    int
	}{
		{fetch.Stats{Waiting: waiting}, "Already up to date", 0},
		{fetch.Stats{Waiting: waiting, Errors: failed}, "Fetch complete (1 errors)", 1},
	} {
		m := NewModel(workdir, t.TempDir())
		m.Update(tuisocial.FetchCompletedMsg{Stats: row.stats})
		logs := m.host.State().ErrorLogCount()
		if got := m.host.State().Message; got != row.message || logs != row.logs {
			t.Errorf("status line = %q with %d log lines, want %q with %d", got, logs, row.message, row.logs)
		}
	}
}
