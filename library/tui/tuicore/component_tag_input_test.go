// component_tag_input_test.go - The tag input edits its text by character
package tuicore

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestTagField_backspaceCutsOneCharacter: n, é, backspace and enter give the tag n.
func TestTagField_backspaceCutsOneCharacter(t *testing.T) {
	var tags []string
	field := NewTagField().Value(&tags)
	field.Focus()
	for _, msg := range []tea.KeyPressMsg{{Code: 'n', Text: "n"}, {Code: 'é', Text: "é"}, {Code: tea.KeyBackspace}, {Code: tea.KeyEnter}} {
		field.Update(msg)
	}
	if len(tags) != 1 || tags[0] != "n" {
		t.Errorf("tags = %q, want [n]", tags)
	}
}
