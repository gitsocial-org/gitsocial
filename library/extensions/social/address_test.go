// address_test.go - Tests for the stored address of a repository identity
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestRepositoryAddress_eachStep: the workspace, a registered fork, a git remote and a list member give their stored address in that order, and an identity with none gives itself.
func TestRepositoryAddress_eachStep(t *testing.T) {
	t.Parallel()
	workdir := cloneFixture(t)
	const (
		origin = "git@host.example.invalid:o/ws.git"
		fork   = "git@host.example.invalid:o/fork.git"
		remote = "git@host.example.invalid:o/up.git"
		member = "git@host.example.invalid:o/member.git"
		second = "https://host.example.invalid/o/up.git"
		none   = "https://host.example.invalid/o/none"
	)
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "up", remote}); err != nil {
		t.Fatalf("add the git remote: %v", err)
	}
	if err := gitmsg.AddFork(workdir, fork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	// The origin is only in the value, so no other step can give its address.
	ws := gitmsg.ReadWorkspace(workdir)
	ws.RepoURL, ws.Address = protocol.NormalizeURL(origin), origin
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	for _, address := range []string{member, second} {
		if res := AddRepositoryToList(ws, "follow", address, "main", false); !res.Success {
			t.Fatalf("AddRepositoryToList(%s) failed: %v", address, res.Error)
		}
	}
	tests := []struct {
		step    string
		address string
		want    protocol.Address
	}{
		{"the workspace", origin, origin},
		{"a registered fork", fork, fork},
		{"a git remote before a list member", remote, remote},
		{"a list member", member, member},
		{"no stored address", none, none},
	}
	for _, tt := range tests {
		identity := protocol.NormalizeURL(tt.address)
		if identity == tt.address && tt.step != "no stored address" {
			t.Fatalf("%s: the identity %q should differ from the address", tt.step, identity)
		}
		if got := RepositoryAddress(ws, identity); got != tt.want {
			t.Errorf("RepositoryAddress(%s) of %s = %q, want %q", identity, tt.step, got, tt.want)
		}
	}
}
