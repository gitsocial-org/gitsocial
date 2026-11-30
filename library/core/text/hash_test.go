// hash_test.go - Tests for the short hash of a text
package text

import "testing"

// TestShortHash_value: the short hash of a text keeps the value of the fork remote names and serve directories that exist.
func TestShortHash_value(t *testing.T) {
	cases := map[string]string{
		"https://github.com/u/r": "c0bca14e",
		"/work/my-repo":          "17a2afa4",
		"/p/é":                   "0017087b",
		"":                       "00000000",
	}
	for input, want := range cases {
		if got := ShortHash(input); got != want {
			t.Errorf("ShortHash(%q) = %q, want %q", input, got, want)
		}
	}
}
