// form_release_test.go - The release edit form: a failed load and a long body
package tuirelease

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestReleaseEditFormLoadFailureSurfaces checks that the edit form says why it bounced back.
func TestReleaseEditFormLoadFailureSurfaces(t *testing.T) {
	view := newReleaseEditFormView(t.TempDir())
	state := &tuicore.State{}
	view.Update(releaseEditFormLoadedMsg{Err: errors.New("release not found")}, state)
	if state.Message != "release not found" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
}

// TestReleaseEditForm_bodyHasNoCharacterLimit: a body of 10,000 characters is in the form data in full after its field takes the focus and loses it, and a character that the user types goes into it.
func TestReleaseEditForm_bodyHasNoCharacterLimit(t *testing.T) {
	body := strings.Repeat("0123456789abcdefghi\n", 500) + "end"
	form := newReleaseEditForm(t.TempDir(), release.Release{Subject: "A release", Body: body})
	form.bodyField.Focus()
	form.bodyField.Blur()
	if form.data.Body != body {
		t.Errorf("the body after the focus has %d characters, want %d", len(form.data.Body), len(body))
	}
	form.bodyField.Focus()
	form.bodyField.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	form.bodyField.Blur()
	if form.data.Body != body+"x" {
		t.Errorf("the body after a typed character has %d characters, want %d", len(form.data.Body), len(body)+1)
	}
}
