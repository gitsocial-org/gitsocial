// split_test.go - Tests for the comma-separated list helpers
package text

import (
	"reflect"
	"testing"
)

func TestSplitCSV(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"", nil},
		{"   ", nil},
		{"alice@example.com", []string{"alice@example.com"}},
		{" alice@example.com , bob@example.com ", []string{"alice@example.com", "bob@example.com"}},
		{"alice@example.com,,", []string{"alice@example.com"}},
		{"alice@example.com,", []string{"alice@example.com"}},
		{"alice@example.com,,bob@example.com", []string{"alice@example.com", "bob@example.com"}},
		{",", []string{}},
	}
	for _, c := range cases {
		if got := SplitCSV(c.input); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitCSV(%q) = %v, want %v", c.input, got, c.want)
		}
	}
}
