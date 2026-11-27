// version.go - The order of the versions of a message and the fields that an edit cannot change
package protocol

// originFields are the header fields that carry the origin of an imported message.
var originFields = []string{"origin-author-email", "origin-author-name", "origin-platform", "origin-time", "origin-url"}

// FixedFields are the header fields of a message that take the value of its first version.
var FixedFields = append([]string{"type", "adopts", "original", "reply-to", "pull-request"}, originFields...)

// LaterVersion reports whether version a is later than version b: the later author time, then the higher hash.
func LaterVersion(aTime int64, aHash string, bTime int64, bHash string) bool {
	if aTime != bTime {
		return aTime > bTime
	}
	return aHash > bHash
}
