// json_keys_test.go - The JSON keys of each value of the package
package memo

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

// TestMemoJSON_keys: the JSON of a memo has the keys of its head and of its own fields, each at the top level.
func TestMemoJSON_keys(t *testing.T) {
	want := strings.Fields("Author Body Branch ID IsEdited IsRetracted IsStale IsVirtual Labels Origin Repository Subject Tier Timestamp")
	if got := jsonKeys(t, Memo{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a memo = %v, want %v", got, want)
	}
}
