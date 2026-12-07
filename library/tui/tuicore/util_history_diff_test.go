// util_history_diff_test.go - The version that the diff of a row of a history compares with
package tuicore

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestHistoryDiff_proposalAgainstTheBaseline checks that d compares a row with the nearest older version of the repository of the item, never with a proposal of another repository.
func TestHistoryDiff_proposalAgainstTheBaseline(t *testing.T) {
	owner, fork := protocol.RepoID("https://example.invalid/owner/repo"), protocol.RepoID("https://example.invalid/fork/repo")
	row := func(name string) VersionItem {
		repo, editOf := owner, "#commit:v1v1v1v1v1v1@gitmsg/pm"
		if name[0] == 'p' {
			repo = fork
		}
		if name == "v1" {
			editOf = ""
		}
		return messageVersion{MessageVersionItem{Version: gitmsg.MessageVersion{ID: name, RepoURL: repo, IsProposal: repo == fork, CommitHash: name, Branch: "gitmsg/pm", Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), EditOf: editOf}}}
	}
	cases := []struct {
		name string
		rows []string
		from map[string]string
	}{
		{"two proposals in a row", []string{"p2", "p1", "v2", "v1"}, map[string]string{"p2": "v2", "p1": "v2", "v2": "v1", "v1": ""}},
		{"a version after a proposal", []string{"v2", "p1", "v1"}, map[string]string{"v2": "v1", "p1": "v1"}},
		{"a proposal older than each edit of the owner", []string{"v3", "v2", "p1", "v1"}, map[string]string{"v3": "v2", "v2": "v1", "p1": "v1"}},
	}
	for _, tc := range cases {
		view := NewHistoryView(t.TempDir(), HistoryConfig{ParamName: "issueID", DiffLoc: LocPMIssueHistoryDiff})
		state := &State{Router: NewRouter(LocPMIssueHistory("issue"))}
		items := make([]VersionItem, 0, len(tc.rows))
		for _, name := range tc.rows {
			items = append(items, row(name))
		}
		view.Update(historyLoadedMsg{param: "issueID", items: items}, state)
		for i, name := range tc.rows {
			want, ok := tc.from[name]
			if ok {
				nav, _ := view.Update(keyMsg("d"), state)().(NavigateMsg)
				if got := nav.Location.Params["from"]; got != want || nav.Location.Params["to"] != name {
					t.Errorf("%s: d on %s compares %q with %q, want %q", tc.name, name, nav.Location.Params["to"], got, want)
				}
			}
			if i < len(tc.rows)-1 {
				view.Update(keyMsg("down"), state)
			}
		}
	}
}
