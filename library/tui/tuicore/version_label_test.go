// version_label_test.go - The label and the number of a version and of a proposal in a history
package tuicore

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// messageVersion is a version item of a message with the content as its detail.
type messageVersion struct{ MessageVersionItem }

func (m messageVersion) RenderDetail(int) string { return m.Version.Content }

// TestVersionLabel_proposal checks that a row that the reader marks as a proposal is never the current version, and that only the versions take a number.
func TestVersionLabel_proposal(t *testing.T) {
	owner, fork := protocol.RepoID("https://example.invalid/owner/repo"), protocol.RepoID("https://example.invalid/fork/repo")
	row := func(hash string, repo protocol.RepoID, editOf string) gitmsg.MessageVersion {
		return gitmsg.MessageVersion{ID: string(repo) + "#commit:" + hash + "@gitmsg/pm", Hash: hash, RepoURL: repo, IsProposal: repo != owner, Branch: "gitmsg/pm", Author: resolve.Author{Name: "A"}, Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Content: hash, EditOf: editOf}
	}
	edit := "#commit:aaaaaaaaaaaa@gitmsg/pm"
	rows := []gitmsg.MessageVersion{row("dddddddddddd", fork, edit), row("cccccccccccc", owner, edit), row("bbbbbbbbbbbb", fork, edit), row("aaaaaaaaaaaa", owner, "")}
	items := make([]VersionItem, len(rows))
	for i, label := range resolve.HistoryLabels([]bool{true, false, true, false}, true) {
		rows[i].Number, rows[i].Label = label.Number, label.Label
		items[i] = messageVersion{MessageVersionItem{Version: rows[i]}}
	}
	p := NewVersionPicker()
	p.SetSize(120, 40)
	p.SetItems(items)
	list := p.Render()
	for _, want := range []string{"2 versions, 2 proposals", "Proposal - dddddddddddd", "Version 2 (current) - cccccccccccc", "Proposal - bbbbbbbbbbbb", "Version 1 (original) - aaaaaaaaaaaa"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list has no row %q:\n%s", want, list)
		}
	}
	if strings.Contains(list, "Version 3") || strings.Contains(list, "Version 4") {
		t.Errorf("the list numbers a proposal:\n%s", list)
	}
	p.HandleKey("enter")
	if detail := p.Render(); !strings.Contains(strings.SplitN(detail, "\n", 2)[0], "Proposal") || strings.Contains(detail, "current") {
		t.Errorf("the detail of the newest proposal = %q, want a proposal that is not current", detail)
	}
	p.HandleKey("right")
	if detail := p.Render(); !strings.Contains(detail, "Version 2 of 2 (current)") {
		t.Errorf("the detail of the newest version = %q, want Version 2 of 2 (current)", detail)
	}
	history := make([]gitmsg.MessageVersion, 0, len(p.Items()))
	for _, item := range p.Items() {
		history = append(history, item.(messageVersion).Version)
	}
	versions := MessageDiffVersions(history)
	labels := make([]string, 0, len(versions))
	for _, ver := range versions {
		labels = append(labels, ver.Label)
	}
	if got := strings.Join(labels, " "); got != "original proposal current proposal" {
		t.Errorf("the labels of the diff from the oldest row = %q, want original proposal current proposal", got)
	}
}
