// identity.go - Core identity types
package identity

import (
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// Identity describes a key/email binding declared by an external authority
// (DNS well-known, forge GPG endpoint, forge commits API).
type Identity struct {
	Key   string `json:"key"`
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

// KeyType returns the algorithm portion of the key (e.g. "ssh-ed25519", "gpg").
func (id *Identity) KeyType() string {
	if strings.HasPrefix(id.Key, "gpg:") {
		return "gpg"
	}
	parts := strings.SplitN(id.Key, " ", 2)
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// NormalizeEmail returns the key of the person of an email (resolve.PersonKey), the form of each binding lookup.
func NormalizeEmail(email string) string {
	return resolve.PersonKey(email)
}
