// form_body_test.go - The body field of the pm edit forms has no character limit
package tuipm

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// TestPMEditForms_bodyHasNoCharacterLimit: a body of 10,000 characters is in the form data in full after its field takes the focus and loses it, and a character that the user types goes into it.
func TestPMEditForms_bodyHasNoCharacterLimit(t *testing.T) {
	workdir := formRepo(t)
	body := strings.Repeat("0123456789abcdefghi\n", 500) + "end"
	issue := newIssueEditForm(workdir, pm.Issue{Subject: "An issue", Body: body})
	milestone := newMilestoneEditForm(workdir, pm.Milestone{Subject: "A milestone", Body: body})
	sprint := newSprintEditForm(workdir, pm.Sprint{Subject: "A sprint", Body: body})
	for _, form := range []struct {
		name  string
		field *huh.Text
		body  func() string
	}{
		{"issue", issue.bodyField, issue.Body},
		{"milestone", milestone.bodyField, milestone.Body},
		{"sprint", sprint.bodyField, sprint.Body},
	} {
		form.field.Focus()
		form.field.Blur()
		if got := form.body(); got != body {
			t.Errorf("%s: the body after the focus has %d characters, want %d", form.name, len(got), len(body))
		}
		form.field.Focus()
		form.field.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		form.field.Blur()
		if got := form.body(); got != body+"x" {
			t.Errorf("%s: the body after a typed character has %d characters, want %d", form.name, len(got), len(body)+1)
		}
	}
}
