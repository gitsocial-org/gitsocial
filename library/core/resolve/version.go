// version.go - The order of the versions of a message and the fields that an edit cannot change
package resolve

import "github.com/gitsocial-org/gitsocial/library/core/protocol"

// FixedFields are the header fields of a message that take the value of its first version.
var FixedFields = append([]string{"type", "adopts", "original", "reply-to", "pull-request"}, protocol.OriginFields...)

// LaterVersion reports whether version a is later than version b: the later time, then the higher hash.
func LaterVersion(aTime int64, aHash string, bTime int64, bHash string) bool {
	if aTime != bTime {
		return aTime > bTime
	}
	return aHash > bHash
}
