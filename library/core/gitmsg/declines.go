// declines.go - Published decline markers, one ref per declined proposal at
// refs/gitmsg/core/declines/<hash> (subject = the proposal's ref). The marker
// rides the bulk refs/gitmsg/* push, so on fetch a proposer learns the owner
// declined its cross-repo proposal and the owner's choice survives a re-clone
// (the decline is otherwise local). Accept takes precedence (GITMSG.md §1.5);
// acceptance itself needs no marker, since the owner's mirror edit carries it.
package gitmsg

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// DeclinesRefPrefix is the ref namespace for published decline markers.
const DeclinesRefPrefix = "refs/gitmsg/core/declines/"

// AddDecline publishes that proposalRef has been declined by this workspace.
// Idempotent: re-publishing the same proposal is a no-op.
func AddDecline(workdir, proposalRef string) error {
	if proposalRef == "" {
		return fmt.Errorf("empty proposal ref")
	}
	ref := declineRefPath(proposalRef)
	if _, err := git.ReadRef(workdir, ref); err == nil {
		return nil
	}
	hash, err := git.CreateCommitTree(workdir, proposalRef+"\n", "")
	if err != nil {
		return fmt.Errorf("create decline ref commit: %w", err)
	}
	return git.WriteRef(workdir, ref, hash)
}

// ReadDeclines returns the proposal that the subject of each decline ref under a prefix names; the subject is read with no repository of its message, as the writer gives each subject its repository.
func ReadDeclines(workdir, prefix string) ([]protocol.CommitKey, error) {
	out, err := git.ExecGit(workdir, []string{"for-each-ref", "--format=%(contents:subject)", prefix})
	if err != nil {
		return nil, fmt.Errorf("read decline refs %s: %w", prefix, err)
	}
	var proposals []protocol.CommitKey
	for _, line := range strings.Fields(out.Stdout) {
		if p, ok := resolve.RefKey(line, ""); ok {
			proposals = append(proposals, protocol.CommitKey{RepoURL: p.RepoURL, Hash: p.Hash})
		}
	}
	return proposals, nil
}

// declineRefPath returns the per-proposal marker ref, keyed by the repository and the hash of the proposal ref, so each branch text of one proposal names one ref.
func declineRefPath(proposalRef string) string {
	key := proposalRef
	if p := protocol.ParseRef(proposalRef); p.Value != "" {
		key = protocol.CreateRef(protocol.RefTypeCommit, p.Value, p.Repository, "")
	}
	h := sha256.Sum256([]byte(key))
	return DeclinesRefPrefix + hex.EncodeToString(h[:6])
}
