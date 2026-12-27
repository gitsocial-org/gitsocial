// credential_host.go - The endpoint host whose key pair signs the requests to an s3 remote
package client

import (
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// CredentialHost maps a remote name, an s3 address or an endpoint host to the key of the credentials file; a remote gives the host of its s3 push URL, else of its fetch URL.
func CredentialHost(ws gitmsg.Workspace, arg string) (string, error) {
	target := arg
	remotes, _ := git.ListRemotes(ws.Dir) // a failed read is no remote, so arg is an address or a host
	for _, r := range remotes {
		if r.Name != arg {
			continue
		}
		if strings.HasPrefix(r.PushURL, "s3://") {
			target = r.PushURL
		} else if r.URL != "" {
			target = r.URL
		}
	}
	if strings.HasPrefix(target, "s3://") {
		host, _, _, err := objstore.ParseS3URL(target)
		if err != nil {
			return "", fmt.Errorf("resolve endpoint host: %w", err)
		}
		return host, nil
	}
	if target != arg {
		return "", fmt.Errorf("remote %q is %s, not an s3 remote", arg, target)
	}
	host := strings.ToLower(strings.TrimSpace(arg))
	if host == "" || strings.ContainsAny(host, "/ ") {
		return "", fmt.Errorf("not a remote name or endpoint host: %q", arg)
	}
	return host, nil
}
