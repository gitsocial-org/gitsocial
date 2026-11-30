// util_click_test.go - A click on a desktop message opens the notification of the repository that its reference names
package tuisocial

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestResolveClick_repositoryOfTheReference checks that of two notifications with one hash in two repositories, a click takes the one of the repository of its reference.
func TestResolveClick_repositoryOfTheReference(t *testing.T) {
	const hash = "abc123def4567890"
	getFn := func(string, bool) (tuicore.NotificationsResult, error) {
		meta := []tuicore.NotificationMeta{
			{RepoURL: "https://github.com/a/r", Hash: hash, Type: "comment", IsRead: true},
			{RepoURL: "https://github.com/b/r", Hash: hash, Type: "comment", IsRead: true},
		}
		items := []tuicore.DisplayItem{
			tuicore.Item{ID: "https://github.com/a/r#commit:" + hash, Ext: "social", Type: "comment"},
			tuicore.Item{ID: "https://github.com/b/r#commit:" + hash, Ext: "social", Type: "comment"},
		}
		return tuicore.NotificationsResult{Items: items, Meta: meta}, nil
	}
	msg, ok := resolveClick(t.TempDir(), "https://github.com/b/r#commit:abc123def456", getFn).(clickResolvedMsg)
	if !ok || msg.repoURL != "https://github.com/b/r" || msg.hash != hash {
		t.Errorf("resolveClick = %+v, want the notification of https://github.com/b/r", msg)
	}
}
