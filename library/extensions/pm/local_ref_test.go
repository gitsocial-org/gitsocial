// local_ref_test.go - Tests of the stored references that a pm writer carries
package pm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// TestLocalItemRef_storedReferenceOfAnIssue: a stored reference that a pm writer carries has no repository for the workspace, and keeps its hint as protocol.CreateRef writes it.
func TestLocalItemRef_storedReferenceOfAnIssue(t *testing.T) {
	ws := gitmsg.Workspace{RepoURL: "https://example.test/o/ws"}
	for _, tc := range []struct {
		ref  protocol.ResolvedRef
		want string
	}{
		{protocol.ResolvedRef{RepoURL: ws.RepoURL, Hash: "aaaaaaaaaaaa", Branch: "gitmsg/pm"}, "#commit:aaaaaaaaaaaa@gitmsg/pm"},
		{protocol.ResolvedRef{RepoURL: ws.RepoURL, Hash: "aaaaaaaaaaaa"}, "#commit:aaaaaaaaaaaa"},
		{protocol.ResolvedRef{RepoURL: "https://example.test/o/fork", Hash: "bbbbbbbbbbbb", Branch: "gitmsg/pm"}, "https://example.test/o/fork#commit:bbbbbbbbbbbb@gitmsg/pm"},
		{protocol.ResolvedRef{RepoURL: ws.RepoURL, Hash: "cccccccccccc", Branch: "gitmsg/a+b"}, "#commit:cccccccccccc"},
	} {
		if got := social.LocalItemRef(ws, tc.ref); got != tc.want {
			t.Errorf("social.LocalItemRef(%+v) = %q, want %q", tc.ref, got, tc.want)
		}
	}
}
