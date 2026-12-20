// view_identity_test.go - Tests of the verification status line of the Identity view
package tuiviews

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestIdentityView_badgeShowsTheEmail: the status line of a verified binding shows the email of the binding after the mark.
func TestIdentityView_badgeShowsTheEmail(t *testing.T) {
	v := NewIdentityView(t.TempDir())
	v.loaded = &identityLoadedMsg{name: "Ann", email: "ann@example.test", signingKey: "key", format: "ssh", signerKey: "SHA256:placeholder",
		binding: &identity.Binding{KeyFingerprint: "SHA256:placeholder", Email: "ann@example.test", Source: identity.SourceDNS, Verified: true}}
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocConfig("core"))}
	for _, line := range strings.Split(ansiEscape.ReplaceAllString(v.Render(state), ""), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Status") {
			if !strings.Contains(line, "⚿ <ann@example.test>") {
				t.Errorf("status line = %q, want the mark with the email of the binding", line)
			}
			return
		}
	}
	t.Error("no status line")
}
