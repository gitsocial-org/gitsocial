// types_test.go - Tests for protocol type helpers
package protocol

import (
	"testing"
)

func TestSplitSubjectBody(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantSubject string
		wantBody    string
	}{
		{"subject only", "Fix login bug", "Fix login bug", ""},
		{"subject and body", "Fix login bug\n\nDetailed description", "Fix login bug", "Detailed description"},
		{"empty", "", "", ""},
		{"whitespace", "  Subject  \n  Body  ", "Subject", "Body"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			subject, body := SplitSubjectBody(tt.content)
			if subject != tt.wantSubject {
				t.Errorf("subject = %q, want %q", subject, tt.wantSubject)
			}
			if body != tt.wantBody {
				t.Errorf("body = %q, want %q", body, tt.wantBody)
			}
		})
	}
}
