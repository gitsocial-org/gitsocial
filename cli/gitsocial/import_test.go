// import_test.go - Tests for the source of an import
package main

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestImportSource_addressOfTheArgument: an argument with no scheme gets https:// in the address too, and the origin of the workspace is the address as git has it.
func TestImportSource_addressOfTheArgument(t *testing.T) {
	t.Parallel()
	ws := gitmsg.Workspace{Address: "git@host.example.invalid:o/r.git"}
	tests := []struct {
		args        []string
		wantAddress protocol.Address
		wantURL     string
	}{
		{[]string{"host.example.invalid/o/r"}, "https://host.example.invalid/o/r", "https://host.example.invalid/o/r"},
		{[]string{"git@host.example.invalid:o/r.git"}, "git@host.example.invalid:o/r.git", "git@host.example.invalid:o/r.git"},
		{nil, "git@host.example.invalid:o/r.git", "git@host.example.invalid:o/r.git"},
	}
	for _, tt := range tests {
		address, rawURL, err := importSource(ws, tt.args)
		if err != nil || address != tt.wantAddress || rawURL != tt.wantURL {
			t.Errorf("importSource(%v) = %q, %q, %v, want %q, %q", tt.args, address, rawURL, err, tt.wantAddress, tt.wantURL)
		}
	}
	if _, _, err := importSource(gitmsg.Workspace{}, nil); err == nil {
		t.Error("importSource() with no argument and no origin gave no error")
	}
}
