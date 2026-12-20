// badge.go - The glyph of the verified mark and the function that removes it from a text of a user
package text

import "strings"

// Badge is the glyph of the verified mark.
const Badge = "⚿"

// WithoutBadge returns the text with each verified glyph removed, so a text of a user shows no mark.
func WithoutBadge(s string) string {
	return strings.ReplaceAll(s, Badge, "")
}
