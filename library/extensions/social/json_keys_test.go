// json_keys_test.go - The JSON keys of each value of the package
package social

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// jsonKeys gives the sorted top-level keys of the JSON of a value.
func jsonKeys(t *testing.T, value any) []string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// TestPostJSON_keys: the JSON of a post has the keys of its head and of its own fields, each at the top level, and its text only as Content.
func TestPostJSON_keys(t *testing.T) {
	want := strings.Fields("Action ActionSubject Author Branch Closes Content Depth Display EditOf Editor HasProposedEdits HeaderExt HeaderState HeaderType ID Interactions IsEdited IsProposal IsRetracted IsStale IsVirtual Labels Origin Original OriginalExtension OriginalType ReplyTo Repository Timestamp Type")
	if got := jsonKeys(t, Post{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a post = %v, want %v", got, want)
	}
}
