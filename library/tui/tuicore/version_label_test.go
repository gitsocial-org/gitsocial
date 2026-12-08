// version_label_test.go - The label and the number of a version and of a proposal in a history
package tuicore

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// messageVersion is a version item of a message with the content as its detail.
type messageVersion struct{ MessageVersionItem }

func (m messageVersion) RenderDetail(int) string { return m.Version.Content }

// TestVersionLabel_proposal checks that a row that the reader marks as a proposal is never the current version, and that only the versions take a number.
func TestVersionLabel_proposal(t *testing.T) {
	owner, fork := protocol.RepoID("https://example.invalid/owner/repo"), protocol.RepoID("https://example.invalid/fork/repo")
	row := func(hash string, repo protocol.RepoID, editOf string) VersionItem {
		return messageVersion{MessageVersionItem{Version: gitmsg.MessageVersion{ID: string(repo) + "#commit:" + hash + "@gitmsg/pm", CommitHash: hash, RepoURL: repo, IsProposal: repo != owner, Branch: "gitmsg/pm", AuthorName: "A", Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Content: hash, EditOf: editOf}}}
	}
	edit := "#commit:aaaaaaaaaaaa@gitmsg/pm"
	p := NewVersionPicker()
	p.SetSize(120, 40)
	p.SetItems([]VersionItem{row("dddddddddddd", fork, edit), row("cccccccccccc", owner, edit), row("bbbbbbbbbbbb", fork, edit), row("aaaaaaaaaaaa", owner, "")})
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
	marks := []bool{true, false, true, false}
	for i, item := range p.Items() {
		version := item.(messageVersion).Version
		version.Number, version.Label = gitmsg.VersionLabel(i, marks, version.EditOf != "")
		history = append(history, version)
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
