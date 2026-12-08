// history_test.go - Tests of the numbers and the labels of the versions that history prints
package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// historyRow is a version item of the TUI history with no detail.
type historyRow struct{ tuicore.MessageVersionItem }

func (historyRow) RenderDetail(int) string { return "" }

// TestHistory_numbersOfTheTUI checks that history gives each version of an item with three versions the number and the label of the TUI history, in the text and in --json.
func TestHistory_numbersOfTheTUI(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	id := createdID(t, dir, cacheDir, "pm", "issue", "create", "First title")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", id, "--subject", "Second title")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", id, "--subject", "Third title")
	heading := regexp.MustCompile(`Version (\d+) \((\w+)\)`)
	headings := func(text string) string {
		matches := heading.FindAllStringSubmatch(text, -1)
		rows := make([]string, 0, len(matches))
		for _, m := range matches {
			rows = append(rows, m[1]+" "+m[2])
		}
		return strings.Join(rows, ", ")
	}
	text := headings(mustRunCLI(t, dir, cacheDir, "history", id))
	var versions []struct {
		Number int
		Label  string
	}
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "history", id)), &versions); err != nil {
		t.Fatalf("history --json: %v", err)
	}
	rows := make([]string, 0, len(versions))
	for _, v := range versions {
		rows = append(rows, fmt.Sprintf("%d %s", v.Number, v.Label))
	}
	asJSON := strings.Join(rows, ", ")
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	items, err := tuicore.LoadMessageHistory(tuicore.HistoryLoadContext{Workspace: gitmsg.ReadWorkspace(dir), Ref: id}, "pm", func(m tuicore.MessageVersionItem) tuicore.VersionItem { return historyRow{m} })
	if err != nil {
		t.Fatalf("LoadMessageHistory: %v", err)
	}
	zone.NewGlobal()
	picker := tuicore.NewVersionPicker()
	picker.SetSize(120, 40)
	picker.SetItems(items)
	tui := headings(picker.Render())
	if want := "3 current, 2 v2, 1 original"; tui != want {
		t.Fatalf("the TUI history = %q, want %q", tui, want)
	}
	if text != tui || asJSON != tui {
		t.Errorf("history gives %q, with --json %q, want the numbers of the TUI %q", text, asJSON, tui)
	}
}

// TestHistory_pullRequestHint checks that the history of a pull request ends with one line on stderr that names review pr show --versions, with no line for --json or for an issue.
func TestHistory_pullRequestHint(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	pr := createdID(t, dir, cacheDir, "review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge", "--allow-unpublished-head")
	issue := createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	hint := "gitsocial: review pr diff --from and --to take the numbers of: gitsocial review pr show " + protocol.RefHash(pr) + " --versions\n"
	if _, stderr, code := runInProcess(t, dir, cacheDir, "history", pr); code != ExitSuccess || stderr != hint {
		t.Errorf("history of a pull request: exit %d, stderr %q, want %q", code, stderr, hint)
	}
	for _, args := range [][]string{{"--json", "history", pr}, {"history", issue}} {
		if _, stderr, code := runInProcess(t, dir, cacheDir, args...); code != ExitSuccess || stderr != "" {
			t.Errorf("%v: exit %d, stderr %q, want no line", args, code, stderr)
		}
	}
}
