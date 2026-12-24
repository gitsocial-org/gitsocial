// controls.go - The removal of control characters from a body that a terminal shows
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// WithoutControls returns s with each C0 control, DEL and C1 control removed, also a C1 byte that is not valid UTF-8; a line feed and a tab stay.
func WithoutControls(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		raw := r == utf8.RuneError && size == 1
		drop := (raw && s[i] >= 0x80 && s[i] <= 0x9f) || (!raw && r != '\n' && r != '\t' && unicode.Is(unicode.Cc, r))
		if !drop {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}
