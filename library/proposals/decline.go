// decline.go - Decline a cross-repo proposal: publish a durable decline marker so
// the proposer learns it was declined and the owner's choice survives a re-clone.
// A decline applies nothing (it is the absence of acceptance, recorded durably);
// accept takes precedence over a decline for the same proposal (GITMSG.md §1.5).
package proposals

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// Decline publishes a decline marker for a cross-repo proposal whose canonical
// this workspace owns. Refuses if the proposal was already accepted.
func Decline(ws gitmsg.Workspace, proposalRef string) Result[Outcome] {
	edit, ok := proposalKey(proposalRef)
	if !ok {
		return result.Err[Outcome]("INVALID_REF", "proposal ref must be a fully-qualified commit ref")
	}
	ver, err := cache.GetCanonical(edit)
	if err != nil {
		return result.Err[Outcome]("LOOKUP_FAILED", err.Error())
	}
	if ver == nil || ver.EditRepoURL == ver.CanonicalRepoURL {
		return result.Err[Outcome]("NOT_A_PROPOSAL", "ref is not a cross-repo proposal")
	}
	if ver.CanonicalRepoURL != ws.RepoURL {
		return result.Err[Outcome]("NOT_OWNER", "you do not own this item's canonical")
	}
	if accepted, derr := cache.HasAcceptance(edit); derr == nil && accepted {
		return result.Err[Outcome]("ALREADY_ACCEPTED", "this proposal has already been accepted")
	}
	if declined, derr := cache.HasDecline(edit); derr == nil && declined {
		return result.Err[Outcome]("ALREADY_DECLINED", "this proposal has already been declined")
	}
	pubRef := protocol.CreateRef(protocol.RefTypeCommit, edit.Hash, edit.RepoURL, ver.EditBranch)
	if derr := gitmsg.AddDecline(ws.Dir, pubRef); derr != nil {
		return result.Err[Outcome]("DECLINE_FAILED", derr.Error())
	}
	_ = cache.RecordDecline(edit)
	return result.Ok(Outcome{
		Ext:          extensionOf(protocol.CommitKey{RepoURL: ver.CanonicalRepoURL, Hash: ver.CanonicalHash}),
		CanonicalRef: protocol.CreateRef(protocol.RefTypeCommit, ver.CanonicalHash, ver.CanonicalRepoURL, ver.CanonicalBranch),
	})
}

// extensionOf returns the extension of the cached message of a commit, "" when it has no GitMsg message.
func extensionOf(key protocol.CommitKey) string {
	c, err := cache.GetCommit(key)
	if err != nil {
		return ""
	}
	if msg := protocol.ParseMessage(c.Message); msg != nil {
		return msg.Header.Ext
	}
	return ""
}
