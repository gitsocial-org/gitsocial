// header_text_gate_test.go - The gate that holds the header and the trailer text of a message to core/protocol
package gitmsg

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"testing"
)

// handHeaderText matches a text that starts a header line or a trailer of a message: "GitMsg:", or "GitMsg-" with a trailer name after it.
var handHeaderText = regexp.MustCompile(`GitMsg(:|-[A-Za-z])`)

// TestLibrary_headerTextInProtocol: outside library/core/protocol and the fixtures of library/internal/testutil, no string literal of a non-test Go file of the library or the CLI has the text of a header or a trailer, so each message is built by protocol.FormatMessage and its header line is found by protocol.HeaderLineStart.
func TestLibrary_headerTextInProtocol(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/protocol" || f.pkg == "library/internal/testutil" {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if text, err := strconv.Unquote(lit.Value); err == nil && handHeaderText.MatchString(text) {
				t.Errorf("%s/%s has the text %s: build the message with protocol.FormatMessage and read it with protocol.ParseMessage", f.pkg, f.name, lit.Value)
			}
			return true
		})
	}
}
