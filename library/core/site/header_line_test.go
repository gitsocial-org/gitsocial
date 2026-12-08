// header_line_test.go - Tests of the header line that the site reads from a walked commit
package site

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestExtractHeaderLine_equalsTheParser: the header line of a walked commit is the first line that starts with "GitMsg: ", the line that protocol.ParseMessage takes as the header, and the clean content is the text before it.
func TestExtractHeaderLine_equalsTheParser(t *testing.T) {
	for _, tc := range []struct{ message, header, content string }{
		{"", "", ""},
		{"plain text", "", "plain text"},
		{`GitMsg: ext="social"; v="0.1.0"`, `GitMsg: ext="social"; v="0.1.0"`, ""},
		{"Hi\n\n" + `GitMsg: ext="social"; v="0.1.0"`, `GitMsg: ext="social"; v="0.1.0"`, "Hi"},
		{"Hi\r\n" + `GitMsg: ext="social"; v="0.1.0"` + "\r\n", `GitMsg: ext="social"; v="0.1.0"` + "\r", "Hi"},
		{"Hi\n " + `GitMsg: ext="social"; v="0.1.0"`, "", "Hi\n " + `GitMsg: ext="social"; v="0.1.0"`},
		{"Hi\nGitMsg:x", "", "Hi\nGitMsg:x"},
		{"Hi\nGitMsg: one\nGitMsg: two", "GitMsg: one", "Hi"},
	} {
		if got := extractHeaderLine(tc.message); got != tc.header {
			t.Errorf("extractHeaderLine(%q) = %q, want %q", tc.message, got, tc.header)
		}
		if got := protocol.ExtractCleanContent(tc.message); got != tc.content {
			t.Errorf("ExtractCleanContent(%q) = %q, want %q", tc.message, got, tc.content)
		}
		if msg := protocol.ParseMessage(tc.message); msg != nil && msg.Content != tc.content {
			t.Errorf("ParseMessage(%q).Content = %q, want %q", tc.message, msg.Content, tc.content)
		}
	}
}
