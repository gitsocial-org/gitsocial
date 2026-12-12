// edit_origin_test.go - Tests of the origin fields of the edits of an import
package importpkg

import (
	"maps"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// TestImport_editOriginOfItsCaller: the close edit of a new issue writes the origin of the forge close, and the parent edit of a new issue, whose caller gives no origin, writes none and is an act of the person who runs the import; the issue keeps its forge author.
func TestImport_editOriginOfItsCaller(t *testing.T) {
	opts := newRunOptions(t)
	a := emptyPlans()
	a.pmPlan.Issues = append(a.pmPlan.Issues,
		ImportIssue{ExternalID: "1", Number: 1, Title: "Parent", State: "closed", AuthorName: "A", AuthorEmail: "a@example.com", CreatedAt: fakeCreatedAt, ClosedAt: fakeClosedAt, ClosedByName: "B", ClosedByEmail: "b@example.com"},
		ImportIssue{ExternalID: "2", Number: 2, Title: "Child", State: "open", AuthorName: "C", AuthorEmail: "c@example.com", CreatedAt: fakeCreatedAt, ParentID: "1"})
	if _, _, err := Run(a, opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	parent, child := mappedHash(t, opts, "issue", "1"), mappedHash(t, opts, "issue", "2")
	edits := map[string]map[string]string{}
	authors := map[string]string{}
	for _, c := range branchCommits(t, opts.Workspace.Dir, pm.PMBranch) {
		msg := protocol.ParseMessage(c.Message)
		if msg == nil || msg.Header.Fields["edits"] == "" {
			continue
		}
		item := protocol.ParseRef(msg.Header.Fields["edits"]).Value
		edits[item], authors[item] = map[string]string{}, c.Email
		for _, name := range protocol.OriginFields {
			if value, ok := msg.Header.Fields[name]; ok {
				edits[item][name] = value
			}
		}
	}
	wantClose := map[string]string{"origin-author-email": "b@example.com", "origin-author-name": "B", "origin-platform": "github", "origin-time": "2024-07-01T09:30:00Z", "origin-url": "https://github.com/acme/widgets/issues/1"}
	if !maps.Equal(edits[parent], wantClose) {
		t.Errorf("the close edit has the origin fields %v, want %v", edits[parent], wantClose)
	}
	if got, ok := edits[child]; !ok || len(got) != 0 || authors[child] != opts.Workspace.Email {
		t.Errorf("the parent edit has the origin fields %v by %s, want an edit with none by %s", got, authors[child], opts.Workspace.Email)
	}
	issue := pm.GetIssue(gitmsg.ReadWorkspace(opts.Workspace.Dir), "#commit:"+child)
	if !issue.Success || issue.Data.Author.Email != "c@example.com" || issue.Data.Origin == nil {
		t.Errorf("the child issue = %+v, want the author c@example.com and its origin", issue.Data)
	}
}
