// commit_glyph_test.go - Tests of the glyph of the item of a commit
package notifications

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCommitGlyph_defaultTypeOfEachExtension: a header with no type has the glyph of the default type of its extension, and a post for an unknown extension.
func TestCommitGlyph_defaultTypeOfEachExtension(t *testing.T) {
	for _, tc := range []struct{ ext, want string }{
		{"social", "post"},
		{"pm", "issue"},
		{"review", "pull-request"},
		{"release", "release"},
		{"memo", "memo"},
		{"other", "post"},
	} {
		message := "Text\n\nGitMsg: ext=\"" + tc.ext + "\"; v=\"0.1.0\""
		if got, want := commitGlyph(message, "gitmsg/"+tc.ext), protocol.TypeGlyph(tc.want, ""); got != want {
			t.Errorf("commitGlyph(%s) = %q, want %q, the glyph of %s", tc.ext, got, want, tc.want)
		}
	}
}
