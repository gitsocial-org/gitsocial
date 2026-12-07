// util_history_diff.go - Shared navigation helper for history-diff routes.
package tuicore

import (
	tea "charm.land/bubbletea/v2"
)

// openHistoryDiff returns a command that opens the diff of the selected item against the nearest older version, olderOffset items on (+1 when the latest is first), never a proposal; itemID gives the diff ID of an item, nil for GetID.
func openHistoryDiff(
	picker *VersionPicker,
	state *State,
	idParam string,
	loc func(id, fromID, toID string) Location,
	olderOffset int,
	itemID func(item VersionItem, idx int) string,
) tea.Cmd {
	items := picker.Items()
	if len(items) < 2 {
		return nil
	}
	if itemID == nil {
		itemID = func(item VersionItem, _ int) string { return item.GetID() }
	}
	cursor := picker.Cursor()
	toID := itemID(items[cursor], cursor)
	var fromID string
	for older := cursor + olderOffset; older >= 0 && older < len(items); older += olderOffset {
		if !picker.proposal[older] {
			fromID = itemID(items[older], older)
			break
		}
	}
	id := state.Router.Location().Param(idParam)
	return func() tea.Msg {
		return NavigateMsg{
			Location: loc(id, fromID, toID),
			Action:   NavPush,
		}
	}
}
