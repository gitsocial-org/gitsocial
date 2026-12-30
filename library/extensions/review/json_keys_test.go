// json_keys_test.go - The JSON keys of each value of the package
package review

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

// TestPullRequestJSON_keys: the JSON of a pull request has the keys of its head and of its own fields, each at the top level.
func TestPullRequestJSON_keys(t *testing.T) {
	want := strings.Fields("Adopter Adopts Author Base BaseTip Body Branch ClosedAt ClosedBy Closes Comments DependsOn HasProposedEdits Head HeadTip ID IsDraft IsEdited IsRetracted IsUnpushed Labels MergeBase MergeHead MergedAt MergedBy Origin Repository ReviewSummary Reviewers State Subject Timestamp")
	if got := jsonKeys(t, PullRequest{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a pull request = %v, want %v", got, want)
	}
}

// TestFeedbackJSON_keys: the JSON of a feedback has the keys of its head and of its own fields, each at the top level, and its text only as Content.
func TestFeedbackJSON_keys(t *testing.T) {
	want := strings.Fields("Author Branch Comments Commit Content File ID IsEdited IsRetracted Labels NewLine NewLineEnd OldLine OldLineEnd Origin PullRequest Repository ReviewState Suggestion Timestamp")
	if got := jsonKeys(t, Feedback{}); !slices.Equal(got, want) {
		t.Errorf("JSON keys of a feedback = %v, want %v", got, want)
	}
}
