// import_test.go - Tests for the source of an import
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	importpkg "github.com/gitsocial-org/gitsocial/library/import"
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

// TestCreateAdapter_givesTheTokenToGitHub: the GitHub adapter of an import gives the --token value to each gh child as GH_TOKEN, in the check and in a fetch.
func TestCreateAdapter_givesTheTokenToGitHub(t *testing.T) {
	const token = "tok-fixture"
	bin := t.TempDir()
	seen := filepath.Join(t.TempDir(), "tokens")
	script := "#!/bin/sh\nprintf '%s\\n' \"$GH_TOKEN\" >> '" + seen + "'\nprintf '[]'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatalf("write gh: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "")
	adapter, err := createAdapter(protocol.HostGitHub, "https://forge.example/acme/widgets", "acme", "widgets", "", token)
	if err != nil {
		t.Fatalf("createAdapter: %v", err)
	}
	if _, err := adapter.FetchReleases(importpkg.FetchOptions{}); err != nil {
		t.Fatalf("FetchReleases: %v", err)
	}
	data, err := os.ReadFile(seen)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if err != nil || len(lines) < 2 {
		t.Fatalf("gh children = %q, %v, want the check and the fetch", lines, err)
	}
	for _, got := range lines {
		if got != token {
			t.Errorf("GH_TOKEN of a child = %q, want the --token value", got)
		}
	}
}
