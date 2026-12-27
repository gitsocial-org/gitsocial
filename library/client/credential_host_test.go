// credential_host_test.go - Tests for the endpoint host of a remote
package client

import (
	"context"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestCredentialHost: a remote gives the host of its s3 push URL, else of its s3 fetch URL, an s3 address and a host give their host, and a remote or a text with no s3 host is an error; each call reads the remotes one time.
func TestCredentialHost(t *testing.T) {
	dir, _ := doctorWorkspace(t)
	mustGitIn(t, dir, "remote", "add", "split", "https://example.test")
	mustGitIn(t, dir, "remote", "set-url", "--push", "split", "s3://push.example.test/b/r")
	mustGitIn(t, dir, "remote", "add", "reader", "s3://fetch.example.test/b/r")
	mustGitIn(t, dir, "remote", "set-url", "--push", "reader", "https://example.test/push")
	mustGitIn(t, dir, "remote", "add", "forge", "https://example.test/o/r")
	ws := gitmsg.ReadWorkspace(dir)
	for _, tc := range [][3]string{
		{"split", "push.example.test", ""},
		{"reader", "fetch.example.test", ""},
		{"s3://typed.example.test/b", "typed.example.test", ""},
		{" Host.example.test:9000 ", "host.example.test:9000", ""},
		{"s3://", "", "resolve endpoint host: "},
		{"forge", "", `remote "forge" is https://example.test/o/r, not an s3 remote`},
		{"a/b", "", `not a remote name or endpoint host: "a/b"`},
		{"", "", `not a remote name or endpoint host: ""`},
	} {
		reads := 0
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			reads++
			return git.DefaultExec(ctx, workdir, args)
		})
		host, err := CredentialHost(ws, tc[0])
		restore()
		if reads != 1 {
			t.Errorf("CredentialHost(%q) starts %d git processes, want 1", tc[0], reads)
		}
		if host != tc[1] || (err != nil) != (tc[2] != "") || err != nil && !strings.HasPrefix(err.Error(), tc[2]) {
			t.Errorf("CredentialHost(%q) = %q, %v, want %q and the error %q", tc[0], host, err, tc[1], tc[2])
		}
	}
}
