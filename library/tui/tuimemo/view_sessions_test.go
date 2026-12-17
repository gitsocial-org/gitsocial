// view_sessions_test.go - Tests for the sessions view
package tuimemo

import (
	"strings"
	"testing"

	"charm.land/huh/v2"
)

// TestSessionsView_showsARefusedID: the form of a new session with an id that has a slash gives an error message with the cause.
func TestSessionsView_showsARefusedID(t *testing.T) {
	t.Setenv("MEMO_SESSION_DIR", t.TempDir())
	v := &sessionsView{workdir: t.TempDir(), inputMode: true, newID: "feature/y"}
	v.newForm = huh.NewForm(huh.NewGroup(huh.NewInput().Value(&v.newID)))
	v.newForm.State = huh.StateCompleted
	cmd := v.updateInput(nil)
	if cmd == nil {
		t.Fatal("updateInput() of a refused id gave no message")
	}
	msg, ok := cmd().(sessionSyncMsg)
	if !ok || !msg.isErr || !strings.Contains(msg.summary, "invalid session id") {
		t.Errorf("updateInput() of a refused id = %+v, want an error with the cause", msg)
	}
}
