// workspace_value_test.go - The social cards read the user of the value of their load
package tuisocial

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSocialCards_markTheUserOfTheValue: a timeline load and a search result mark a post of the user of the value as own.
func TestSocialCards_markTheUserOfTheValue(t *testing.T) {
	const me = "me@example.com"
	ws := gitmsg.Workspace{RepoURL: "https://example.com/owner/repo", Email: me}
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	post := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aaa111222333@gitmsg/social", Author: resolve.Author{Name: "Me", Email: me}, Timestamp: at}, Type: social.PostTypePost, Content: "text"}
	timeline := func() tuicore.DisplayItem {
		v := newTimelineView("", false)
		v.Update(TimelineLoadedMsg{Workspace: ws, Posts: []social.Post{post}}, &tuicore.State{})
		item, _ := v.GetDisplayItemAt(0)
		return item
	}
	result := func() tuicore.DisplayItem {
		return searchItemToDisplayItem(ws, search.Item{RepoURL: ws.RepoURL, Hash: "aaa111222333", Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: me, Content: "text", Timestamp: at, Type: "post", Extension: "social"}, false, nil, "")
	}
	for name, item := range map[string]func() tuicore.DisplayItem{"timeline load": timeline, "search result": result} {
		got := item()
		if got == nil || !got.ToCard(nil).Header.IsMe {
			t.Errorf("%s: the card of a post of %s is not own", name, me)
		}
	}
}
