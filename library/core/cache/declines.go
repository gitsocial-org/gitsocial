// declines.go - Decline state: the owner's durable record that a cross-repo
// proposal was declined, keyed on the proposing edit. Mirrors acceptances and is
// published at refs/gitmsg/core/declines/* (see core/gitmsg) so the proposer
// learns and the owner's choice survives a re-clone. Clears the proposed marker.
package cache

import "github.com/gitsocial-org/gitsocial/library/core/protocol"

// RecordDecline records that the proposing edit was declined. Idempotent.
func RecordDecline(edit protocol.CommitKey) error {
	return recordEditMarker("core_edit_declines", edit)
}

// HasDecline reports whether the proposing edit has already been declined.
func HasDecline(edit protocol.CommitKey) (bool, error) {
	return hasEditMarker("core_edit_declines", edit)
}
