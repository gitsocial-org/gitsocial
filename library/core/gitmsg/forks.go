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
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

const forksRefPrefix = "refs/gitmsg/core/forks/"

// ErrForkNotRegistered reports a URL with no live ref under refs/gitmsg/core/forks/.
var ErrForkNotRegistered = errors.New("fork not registered")

// forkIdentities gives the identity of each fork address in its order, and the address of each identity.
func forkIdentities(addresses []string) ([]string, map[string]protocol.Address) {
	forks := make([]string, 0, len(addresses))
	byIdentity := make(map[string]protocol.Address, len(addresses))
	for _, address := range addresses {
		identity := protocol.NormalizeURL(address)
		forks = append(forks, identity)
		byIdentity[identity] = protocol.Address(address)
	}
	return forks, byIdentity
}

// AddFork registers a fork as RegisterFork does, for a caller that does not need the fact.
func AddFork(workdir, forkURL string) error {
	_, err := RegisterFork(workdir, forkURL)
	return err
}

// RegisterFork registers a fork by its address with no user information, keyed by identity; a live fork of that identity is left as it is, but one whose stored address has user information is written again without it. It reports if it wrote an address and removed user information.
func RegisterFork(workdir, forkURL string) (bool, error) {
	address, stripped := protocol.StripUserInformation(protocol.Address(strings.TrimSpace(forkURL)))
	identity := protocol.NormalizeURL(string(address))
	if identity == "" {
		return false, fmt.Errorf("invalid fork URL: %q", protocol.WithoutUserInformation(forkURL))
	}
	refs := forkRefsFor(workdir, identity)
	var withCredentials []resolve.StateTip
	for _, ref := range refs {
		if _, removed := protocol.StripUserInformation(protocol.Address(ref.Message)); removed {
			withCredentials = append(withCredentials, ref)
		}
	}
	if len(refs) > len(withCredentials) {
		return false, nil
	}
	for _, ref := range withCredentials {
		if _, err := RemoveStateRef(workdir, ref.Ref); err != nil {
			return false, fmt.Errorf("add fork: %w", err)
		}
		address, _ = protocol.StripUserInformation(protocol.Address(ref.Message))
	}
	added, err := AddStateRef(workdir, forkRefPath(identity), string(address)+"\n")
	if err != nil {
		return false, fmt.Errorf("add fork: %w", err)
	}
	return added && (stripped || len(withCredentials) > 0), nil
}

// AddForks registers multiple fork URLs and returns the count of new additions; a fork with a ref, live or removed, is skipped.
func AddForks(workdir string, forkURLs []string) (int, error) {
	added := 0
	for _, u := range forkURLs {
		identity := protocol.NormalizeURL(u)
		if identity == "" {
			continue
		}
		if _, err := git.ReadRef(workdir, forkRefPath(identity)); err == nil || len(forkRefsFor(workdir, identity)) > 0 {
			continue
		}
		if err := AddFork(workdir, u); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}

// AddWorkspaceForks registers the fork URLs in the workspace like AddForks, and returns the value read after them.
func AddWorkspaceForks(ws Workspace, forkURLs []string) (Workspace, int, error) {
	added, err := AddForks(ws.Dir, forkURLs)
	return ReadWorkspace(ws.Dir), added, err
}

// RemoveFork tombstones every live fork ref whose address is a spelling of its identity, and writes a tombstone at the key of the identity when it has no ref.
func RemoveFork(workdir, forkURL string) error {
	identity := protocol.NormalizeURL(forkURL)
	if identity == "" {
		return fmt.Errorf("invalid fork URL: %q", protocol.WithoutUserInformation(forkURL))
	}
	refs := forkRefsFor(workdir, identity)
	if len(refs) == 0 {
		return fmt.Errorf("%w: %s", ErrForkNotRegistered, protocol.WithoutUserInformation(forkURL))
	}
	for _, ref := range refs {
		if _, err := RemoveStateRef(workdir, ref.Ref); err != nil {
			return fmt.Errorf("remove fork: %w", err)
		}
	}
	// A tombstone at the key of the identity keeps AddForks from adding a fork that was live under an older key.
	if _, err := git.ReadRef(workdir, forkRefPath(identity)); err != nil {
		if err := writeStateCommit(workdir, forkRefPath(identity), "", ""); err != nil {
			return fmt.Errorf("remove fork: %w", err)
		}
	}
	return nil
}

// forkRefsFor returns every live fork ref whose address normalizes to the identity, with the address as its message, a ref keyed under an older identity rule included.
func forkRefsFor(workdir, identity string) []resolve.StateTip {
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref",
		"--format=%(refname) %(contents:subject)",
		forksRefPrefix,
	})
	if err != nil {
		return nil
	}
	var refs []resolve.StateTip
	for _, line := range strings.Split(result.Stdout, "\n") {
		ref, address, _ := strings.Cut(strings.TrimSpace(line), " ")
		if address = strings.TrimSpace(address); ref != "" && protocol.NormalizeURL(address) == identity {
			refs = append(refs, resolve.StateTip{Ref: ref, Message: address})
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
