// components.go - Component bindings and domain ordering
package tuikeydoc

// CardListKeys defines the shared navigation keys for CardList-based views.
var CardListKeys = []KeyDoc{
	{Key: "j / down", Label: "Move down"},
	{Key: "k / up", Label: "Move up"},
	{Key: "g / home", Label: "Jump to top"},
	{Key: "G / end", Label: "Jump to bottom"},
	{Key: "ctrl+d / pgdown", Label: "Half-page down"},
	{Key: "ctrl+u / pgup", Label: "Half-page up"},
	{Key: "enter", Label: "Open selected item or link"},
	{Key: ";", Label: "Next link"},
	{Key: ",", Label: "Previous link"},
	{Key: "esc", Label: "Unfocus link"},
}

// SectionListKeys defines the shared navigation keys for SectionList-based views.
var SectionListKeys = []KeyDoc{
	{Key: "j / down", Label: "Move down"},
	{Key: "k / up", Label: "Move up"},
	{Key: "g / home", Label: "Jump to top"},
	{Key: "G / end", Label: "Jump to bottom"},
	{Key: "ctrl+d / pgdown", Label: "Half-page down"},
	{Key: "ctrl+u / pgup", Label: "Half-page up"},
	{Key: "enter", Label: "Activate selected item or link"},
	{Key: ";", Label: "Next link"},
	{Key: ",", Label: "Previous link"},
	{Key: "esc", Label: "Unfocus link, then clear the highlight"},
	{Key: "/", Label: "Start inline search"},
	{Key: "n", Label: "Next search match"},
	{Key: "N", Label: "Previous search match"},
	{Key: "enter", Label: "Leave the search input, in search"},
	{Key: "esc", Label: "Close search, in search"},
}

// VersionPickerKeys defines the shared navigation keys for VersionPicker-based views.
var VersionPickerKeys = []KeyDoc{
	{Key: "j / down", Label: "Move down"},
	{Key: "k / up", Label: "Move up"},
	{Key: "g", Label: "Jump to top"},
	{Key: "G", Label: "Jump to bottom"},
	{Key: "home", Label: "Jump to top"},
	{Key: "end", Label: "Jump to bottom"},
	{Key: "ctrl+d / pgdown", Label: "Half-page down"},
	{Key: "ctrl+u / pgup", Label: "Half-page up"},
	{Key: "enter", Label: "Open detail"},
	{Key: "esc / b", Label: "Back (or exit detail)"},
	{Key: "left", Label: "Previous version"},
	{Key: "right", Label: "Next version"},
}

// NavPanelKeys defines the keys of the navigation panel while it has the focus.
var NavPanelKeys = []KeyDoc{
	{Key: "j / down", Label: "Move down, from the last item back to the first"},
	{Key: "k / up", Label: "Move up, from the first item back to the last"},
	{Key: "home", Label: "Jump to Search"},
	{Key: "end", Label: "Jump to Error Log"},
	{Key: "1-9", Label: "Jump to the n-th section, on its first item"},
	{Key: "enter", Label: "Open the item under the cursor"},
	{Key: "esc / tab", Label: "Put the cursor back on the shown view and focus the content"},
}

// domainOrder defines the output order of domains.
var domainOrder = []string{"social", "pm", "review", "release", "memo", "core"}

// domainTitles maps domain IDs to display titles.
var domainTitles = map[string]string{
	"social":  "Social Extension",
	"pm":      "PM Extension",
	"review":  "Review Extension",
	"release": "Release Extension",
	"memo":    "Memo Extension",
	"core":    "Core Views",
}
