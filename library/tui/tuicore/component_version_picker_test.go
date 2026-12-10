// component_version_picker_test.go - SetItems keeps the selected version, and its detail, by its ID
package tuicore

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// stubVersion is a version item with an ID and nothing else.
type stubVersion struct{ id string }

func (s stubVersion) GetID() string                                 { return s.id }
func (s stubVersion) GetTimestamp() time.Time                       { return time.Time{} }
func (s stubVersion) GetEditOf() string                             { return "" }
func (s stubVersion) IsRetracted() bool                             { return false }
func (s stubVersion) RenderListEntry(int, string, bool, int) string { return s.id }
func (s stubVersion) RenderDetail(int) string                       { return "detail " + s.id }
func (s stubVersion) AuthorDisplay(bool) string                     { return "" }
func (s stubVersion) Row() cache.RowKey                             { return cache.RowKey{} }
func (s stubVersion) ProposalState() string                         { return "" }
func (s stubVersion) IsProposal() bool                              { return false }
func (s stubVersion) HistoryLabel() resolve.HistoryLabel            { return resolve.HistoryLabel{} }

// versions returns a version item for each ID.
func versions(ids ...string) []VersionItem {
	items := make([]VersionItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, stubVersion{id: id})
	}
	return items
}

// TestVersionPicker_setItemsKeepsTheDetail checks that a reload in detail mode shows the detail of the same version, that left and esc then act, and that a gone version gives the list.
func TestVersionPicker_setItemsKeepsTheDetail(t *testing.T) {
	p := NewVersionPicker()
	p.SetSize(80, 20)
	p.SetItems(versions("v2", "v1"))
	p.HandleKey("down")
	p.HandleKey("enter")
	p.SetItems(versions("v3", "v2", "v1"))
	if !p.detailMode || p.SelectedItem().GetID() != "v1" || !strings.Contains(p.Render(), "detail v1") {
		t.Fatalf("after a reload: detail = %v, selected = %s, want the detail of v1:\n%s", p.detailMode, p.SelectedItem().GetID(), p.Render())
	}
	p.HandleKey("left")
	if !strings.Contains(p.Render(), "detail v2") {
		t.Errorf("left in the detail after a reload does not show v2:\n%s", p.Render())
	}
	p.HandleKey("esc")
	if p.detailMode || strings.Contains(p.Render(), "detail") {
		t.Errorf("esc after a reload leaves the detail:\n%s", p.Render())
	}
	p.HandleKey("enter")
	p.SetItems(versions("v4", "v1"))
	if p.detailMode || strings.Contains(p.Render(), "detail") {
		t.Errorf("the version of the detail is gone, and the detail stays:\n%s", p.Render())
	}
}
