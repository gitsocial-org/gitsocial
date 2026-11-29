// status_test.go - Tests for time formatting utilities
package social

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

func TestFormatRelativeTime(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name  string
		input time.Time
		want  string
	}{
		{"just now", now.Add(-10 * time.Second), "just now"},
		{"1 minute ago", now.Add(-90 * time.Second), "1 minute ago"},
		{"5 minutes ago", now.Add(-5 * time.Minute), "5 minutes ago"},
		{"1 hour ago", now.Add(-90 * time.Minute), "1 hour ago"},
		{"3 hours ago", now.Add(-3 * time.Hour), "3 hours ago"},
		{"1 day ago", now.Add(-36 * time.Hour), "1 day ago"},
		{"5 days ago", now.Add(-5 * 24 * time.Hour), "5 days ago"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatRelativeTime(gitmsg.Workspace{Now: now}, tt.input)
			if got != tt.want {
				t.Errorf("FormatRelativeTime() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatRelativeTime_againstTheTimeOfTheValue(t *testing.T) {
	at := time.Date(2020, 1, 15, 12, 0, 0, 0, time.UTC)
	if got := FormatRelativeTime(gitmsg.Workspace{Now: at}, at.Add(-5*time.Minute)); got != "5 minutes ago" {
		t.Errorf("FormatRelativeTime(a value of 2020, 5 minutes before) = %q, want 5 minutes ago", got)
	}
	if got := CurrentYearMonth(gitmsg.Workspace{Now: at}); got != "2020-01" {
		t.Errorf("CurrentYearMonth(a value of 2020-01) = %q, want 2020-01", got)
	}
}
