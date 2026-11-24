// forks.go - Fork registry: one state ref per fork at refs/gitmsg/core/forks/<hash>, whose message is the address
package gitmsg

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const forksRefPrefix = "refs/gitmsg/core/forks/"

// ErrForkNotRegistered reports a URL with no live ref under refs/gitmsg/core/forks/.
var ErrForkNotRegistered = errors.New("fork not registered")

// GetForks returns the identity of every fork registered in the workspace.
func GetForks(workdir string) []string {
	addresses := forkAddressList(workdir)
	out := make([]string, 0, len(addresses))
	seen := make(map[string]bool, len(addresses))
	for _, address := range addresses {
		if identity := protocol.NormalizeURL(address); identity != "" && !seen[identity] {
			seen[identity] = true
			out = append(out, identity)
		}
	}
	return out
}

// ForkAddresses maps each registered fork's identity to the address it is fetched from.
func ForkAddresses(workdir string) map[string]string {
	addresses := forkAddressList(workdir)
	out := make(map[string]string, len(addresses))
	for _, address := range addresses {
		if identity := protocol.NormalizeURL(address); identity != "" && out[identity] == "" {
			out[identity] = address
		}
	}
	return out
}

// forkAddressList reads every fork ref's address in one `for-each-ref`, the
// subprocess budget hot interactive paths allow.
func forkAddressList(workdir string) []string {
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref",
		"--format=%(contents:subject)",
		forksRefPrefix,
	})
	if err != nil || result.Stdout == "" {
		return nil
	}
	lines := strings.Split(result.Stdout, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if address := strings.TrimSpace(line); address != "" {
			out = append(out, address)
		}
	}
	return out
}

// AddFork registers a fork by its address, keyed by identity; a live fork under that key is left as it is.
func AddFork(workdir, forkURL string) error {
	address := strings.TrimSpace(forkURL)
	identity := protocol.NormalizeURL(address)
	if identity == "" {
		return fmt.Errorf("invalid fork URL: %q", forkURL)
	}
	if _, err := AddStateRef(workdir, forkRefPath(identity), address+"\n"); err != nil {
		return fmt.Errorf("add fork: %w", err)
	}
	return nil
}

// AddForks registers multiple fork URLs and returns the count of new additions; a fork with a ref, live or removed, is skipped.
func AddForks(workdir string, forkURLs []string) (int, error) {
	added := 0
	for _, u := range forkURLs {
		identity := protocol.NormalizeURL(u)
		if identity == "" {
			continue
		}
		if _, err := git.ReadRef(workdir, forkRefPath(identity)); err == nil {
			continue
		}
		if err := AddFork(workdir, u); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}

// RemoveFork tombstones every live fork ref whose address is a spelling of its identity.
func RemoveFork(workdir, forkURL string) error {
	identity := protocol.NormalizeURL(forkURL)
	if identity == "" {
		return fmt.Errorf("invalid fork URL: %q", forkURL)
	}
	refs := forkRefsFor(workdir, identity)
	if len(refs) == 0 {
		return fmt.Errorf("%w: %s", ErrForkNotRegistered, forkURL)
	}
	for _, ref := range refs {
		if _, err := RemoveStateRef(workdir, ref); err != nil {
			return fmt.Errorf("remove fork: %w", err)
		}
	}
	return nil
}

// forkRefsFor returns every live fork ref whose address normalizes to the identity, a ref keyed under an older identity rule included.
func forkRefsFor(workdir, identity string) []string {
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref",
		"--format=%(refname) %(contents:subject)",
		forksRefPrefix,
	})
	if err != nil {
		return nil
	}
	var refs []string
	for _, line := range strings.Split(result.Stdout, "\n") {
		ref, address, _ := strings.Cut(strings.TrimSpace(line), " ")
		if ref != "" && protocol.NormalizeURL(strings.TrimSpace(address)) == identity {
			refs = append(refs, ref)
		}
	}
	return refs
}

// forkRefPath returns the per-fork ref name for a fork's identity. Hash
// length (12 hex chars = 48 bits) gives ~16M ref-name space, comfortable
// for thousands of forks per workspace.
func forkRefPath(identity string) string {
	h := sha256.Sum256([]byte(identity))
	return forksRefPrefix + hex.EncodeToString(h[:6])
}
