// component_sectionlist_replace_test.go - ReplaceSections keeps the selected item by its key, else by its clamped index
package tuicore

import "testing"

// keyedSections returns one section with an item for each key.
func keyedSections(keys ...string) []Section {
	items := make([]SectionItem, 0, len(keys))
	for _, key := range keys {
		items = append(items, SectionItem{Key: key, Render: func(int, bool, string, *AnchorCollector) []string { return []string{key} }})
	}
	return []Section{{Items: items}}
}

// TestReplaceSections_keepsTheSelectedItem checks that a new item above the selected one moves the index and keeps the item, and that a gone item gives the clamped index.
func TestReplaceSections_keepsTheSelectedItem(t *testing.T) {
	sl := NewSectionList()
	sl.SetSections(keyedSections("a", "b", "c"))
	sl.SetSelected(1)
	sl.ReplaceSections(keyedSections("new", "a", "b", "c"))
	if got := sl.Selected(); got != 2 {
		t.Errorf("a new item above the selected one: selected = %d, want 2 (the item b)", got)
	}
	sl.SetSelected(3)
	sl.ReplaceSections(keyedSections("new", "a"))
	if got := sl.Selected(); got != 1 {
		t.Errorf("the selected item is gone: selected = %d, want the clamped index 1", got)
	}
	sl.SetSelected(0)
	sl.ReplaceSections(keyedSections("a", "b"))
	if got := sl.Selected(); got != 0 {
		t.Errorf("the selected item is gone and its index holds: selected = %d, want 0", got)
	}
}
