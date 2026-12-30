// json_keys_test.go - The JSON keys of each value of the package
package pm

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

// TestIssueJSON_keys: the JSON of an issue has the keys of its head and of its own fields, each at the top level.
func TestIssueJSON_keys(t *testing.T) {
	want := strings.Fields("Adopter Adopts Assignees Author BlockedBy Blocks Body Branch Comments Due HasProposedEdits ID IsEdited IsRetracted IsUnpushed Labels Milestone Origin Parent Related Repository Root Sprint State Subject Timestamp")
	if got := jsonKeys(t, Issue{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of an issue = %v, want %v", got, want)
	}
}

// TestMilestoneJSON_keys: the JSON of a milestone has the keys of its head and of its own fields, each at the top level.
func TestMilestoneJSON_keys(t *testing.T) {
	want := strings.Fields("Author Body Branch ClosedCount Due HasProposedEdits ID IsEdited IsRetracted IsUnpushed IssueCount Labels Origin Repository State Subject Timestamp")
	if got := jsonKeys(t, Milestone{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a milestone = %v, want %v", got, want)
	}
}

// TestSprintJSON_keys: the JSON of a sprint has the keys of its head and of its own fields, each at the top level.
func TestSprintJSON_keys(t *testing.T) {
	want := strings.Fields("Author Body Branch ClosedCount End HasProposedEdits ID IsEdited IsRetracted IsUnpushed IssueCount Labels Origin Repository Start State Subject Timestamp")
	if got := jsonKeys(t, Sprint{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a sprint = %v, want %v", got, want)
	}
}
