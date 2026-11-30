// hash.go - A short hash of a text for a name
package text

import "fmt"

// ShortHash returns eight hex digits of a text, for a remote name or a directory name.
func ShortHash(s string) string {
	h := uint32(0)
	for _, c := range s {
		h = h*31 + uint32(c)
	}
	return fmt.Sprintf("%08x", h)
}
