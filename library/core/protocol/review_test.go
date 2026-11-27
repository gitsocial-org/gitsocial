// review_test.go - Tests for the latest verdict of each reviewer
package protocol

import (
	"maps"
	"testing"
)

func TestLatestVerdicts(t *testing.T) {
	tests := []struct {
		name    string
		reviews []Verdict
		want    map[string]string
	}{
		{"two cases of one email", []Verdict{{"Bob@Example.com", "changes-requested", 100, "aaa"}, {"bob@example.com", "approved", 200, "bbb"}}, map[string]string{"bob@example.com": "approved"}},
		{"tie, higher hash first", []Verdict{{"bob@example.com", "changes-requested", 100, "bbb"}, {"bob@example.com", "approved", 100, "aaa"}}, map[string]string{"bob@example.com": "changes-requested"}},
		{"tie, higher hash last", []Verdict{{"bob@example.com", "approved", 100, "aaa"}, {"bob@example.com", "changes-requested", 100, "bbb"}}, map[string]string{"bob@example.com": "changes-requested"}},
		{"unknown state after a verdict", []Verdict{{"bob@example.com", "changes-requested", 100, "aaa"}, {"bob@example.com", "commented", 200, "bbb"}}, map[string]string{"bob@example.com": "changes-requested"}},
		{"outer spaces", []Verdict{{" bob@example.com ", "approved", 100, "aaa"}, {"bob@example.com", "changes-requested", 50, "bbb"}}, map[string]string{"bob@example.com": "approved"}},
		{"two reviewers", []Verdict{{"bob@example.com", "approved", 100, "aaa"}, {"carol@example.com", "changes-requested", 50, "bbb"}}, map[string]string{"bob@example.com": "approved", "carol@example.com": "changes-requested"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := map[string]string{}
			for key, v := range LatestVerdicts(tt.reviews, func(v Verdict) Verdict { return v }) {
				got[key] = v.State
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("LatestVerdicts() = %v, want %v", got, tt.want)
			}
		})
	}
}
