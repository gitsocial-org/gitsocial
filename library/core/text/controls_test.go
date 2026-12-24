// controls_test.go - Tests for the removal of control characters from a body
package text

import "testing"

func TestWithoutControls_keepsLineFeedAndTab(t *testing.T) {
	cases := map[string]struct{ in, out string }{
		"escape":          {"a\x1b]8;;x\x07b", "a]8;;xb"},
		"bell":            {"a\x07b", "ab"},
		"backspace":       {"a\bb", "ab"},
		"delete":          {"a\x7fb", "ab"},
		"C1 code point":   {"a\u009b31mb", "a31mb"},
		"raw C1 byte":     {"a\x9b31mb", "a31mb"},
		"carriage return": {"a\r\nb", "a\nb"},
		"line feed, tab":  {"a\n\tb  c", "a\n\tb  c"},
		"other bad byte":  {"a\xffb", "a\xffb"},
		"printable text":  {"Alice é ⚿", "Alice é ⚿"},
	}
	for name, c := range cases {
		if got := WithoutControls(c.in); got != c.out {
			t.Errorf("%s: WithoutControls(%q) = %q, want %q", name, c.in, got, c.out)
		}
	}
}
