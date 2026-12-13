// keydoc_test.go - Tests for keydoc utility functions
package tuikeydoc

import (
	"os"
	"strings"
	"testing"
)

func TestCapitalize(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "Hello"},
		{"a", "A"},
		{"", ""},
		{"Hello", "Hello"},
		{"hello world", "Hello world"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := capitalize(tt.input)
			if got != tt.want {
				t.Errorf("capitalize(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestDomainToExtensionName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"social", "Social"},
		{"pm", "PM"},
		{"review", "Review"},
		{"release", "Release"},
		{"cicd", "CI/CD"},
		{"infra", "Infrastructure"},
		{"ops", "Operations"},
		{"security", "Security"},
		{"dm", "DM"},
		{"portfolio", "Portfolio"},
		{"unknown", "unknown"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := domainToExtensionName(tt.input)
			if got != tt.want {
				t.Errorf("domainToExtensionName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestComponentKeys_nonEmpty asserts that each shared navigation table that Generate writes has rows, each with a key and a label.
func TestComponentKeys_nonEmpty(t *testing.T) {
	for name, keys := range map[string][]KeyDoc{"CardList": CardListKeys, "SectionList": SectionListKeys, "VersionPicker": VersionPickerKeys, "NavPanel": NavPanelKeys} {
		if len(keys) == 0 {
			t.Errorf("%s keys are empty", name)
		}
		for i, k := range keys {
			if k.Key == "" {
				t.Errorf("%s keys[%d].Key is empty", name, i)
			}
			if k.Label == "" {
				t.Errorf("%s keys[%d].Label is empty", name, i)
			}
		}
	}
}

func TestDomainOrder(t *testing.T) {
	expected := []string{"social", "pm", "review", "release", "memo", "core"}
	if len(domainOrder) != len(expected) {
		t.Fatalf("domainOrder len = %d, want %d", len(domainOrder), len(expected))
	}
	for i, d := range expected {
		if domainOrder[i] != d {
			t.Errorf("domainOrder[%d] = %q, want %q", i, domainOrder[i], d)
		}
	}
}

func TestDomainTitles(t *testing.T) {
	for _, d := range domainOrder {
		if _, ok := domainTitles[d]; !ok {
			t.Errorf("domainTitles missing entry for %q", d)
		}
	}
}

// TestGeneratedKeysDocIsCurrent fails when documentation/TUI-KEYS.md drifts from the generator; run bin/gitsocial docs keybindings to refresh it.
func TestGeneratedKeysDocIsCurrent(t *testing.T) {
	want, err := os.ReadFile("../../../documentation/TUI-KEYS.md")
	if err != nil {
		t.Fatalf("read TUI-KEYS.md: %v", err)
	}
	got := Generate(CollectAll())
	if string(want) != got {
		t.Error("documentation/TUI-KEYS.md drifted from the generator; run: gitsocial docs keybindings > documentation/TUI-KEYS.md, then go generate ./library/tui/tuiviews")
	}
}

// TestViewActionOnReservedLetter keeps a view's own action on an extension letter in its table and drops the sidebar label.
func TestViewActionOnReservedLetter(t *testing.T) {
	if !viewActionOnReservedLetter(KeyDoc{Key: "M", Label: "read all"}) {
		t.Error("M:read all should keep its row")
	}
	if viewActionOnReservedLetter(KeyDoc{Key: "M", Label: "memos"}) {
		t.Error("M:memos is the sidebar label and should be dropped")
	}
	if viewActionOnReservedLetter(KeyDoc{Key: "q", Label: "quit"}) {
		t.Error("q is not an extension letter")
	}
}

// TestGenerate_navPanelSection asserts that the shared navigation names each key of the navigation panel.
func TestGenerate_navPanelSection(t *testing.T) {
	doc := Generate(nil)
	section, _, _ := strings.Cut(doc, "## Global Keys")
	_, panel, found := strings.Cut(section, "### Navigation Panel")
	if !found {
		t.Fatal("the shared navigation has no Navigation Panel section")
	}
	for _, key := range []string{"`j / down`", "`k / up`", "`home`", "`end`", "`1-9`", "`enter`", "`esc / tab`"} {
		if !strings.Contains(panel, "| "+key+" |") {
			t.Errorf("the Navigation Panel section has no row for %s", key)
		}
	}
}
