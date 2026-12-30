// json_keys_test.go - The JSON keys of each value of the package
package release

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

// TestReleaseJSON_keys: the JSON of a release has the keys of its head and of its own fields, each at the top level.
func TestReleaseJSON_keys(t *testing.T) {
	want := strings.Fields("ArtifactURL Artifacts Author Body Branch Checksums Comments HasProposedEdits ID IsEdited IsRetracted IsUnpushed Labels Origin Prerelease Repository SBOM SignedBy Subject Tag Timestamp Version")
	if got := jsonKeys(t, Release{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a release = %v, want %v", got, want)
	}
}
