// import_avatars_test.go - tests for gitsocial import avatars with no s3 remote
package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// avatarTestPNG writes a 1x1 PNG into a temp directory and returns its path and bytes.
func avatarTestPNG(t *testing.T) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, buf.Bytes()
}

// TestImportAvatars_noRemote: with no s3 remote the import fills the store of the origin and touches no bucket.
func TestImportAvatars_noRemote(t *testing.T) {
	t.Parallel()
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	path, body := avatarTestPNG(t)
	stdout, stderr, code := runCLI(t, dir, cacheDir, "import", "avatars", "--set-email", "ada@example.com", "--set-file", path)
	if code != 0 {
		t.Fatalf("import avatars: exit %d\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "Stored 1 picture") || !strings.Contains(stderr, "next push publishes") {
		t.Errorf("output = %q, stderr = %q, want the stored count and the push hint", stdout, stderr)
	}
	storeDir := site.AvatarStoreDir(cacheDir, protocol.NormalizeURL("https://github.com/test/cli-repo.git"))
	if got, err := os.ReadFile(filepath.Join(storeDir, site.AvatarKey("ada@example.com"))); err != nil || !bytes.Equal(got, body) {
		t.Errorf("store picture = %d bytes, %v", len(got), err)
	}
}

// TestImportAvatars_setFileOfAnotherHost: a set calls no forge, so a URL argument or an origin on a host that is not GitHub stores the picture in the store of that address.
func TestImportAvatars_setFileOfAnotherHost(t *testing.T) {
	t.Parallel()
	path, body := avatarTestPNG(t)
	for _, tt := range []struct{ origin, argument string }{
		{"", "https://example.test/owner/repo"},
		{"git@host.example.test:owner/repo.git", ""},
	} {
		dir, cacheDir := initCLITestRepo(t), t.TempDir()
		args := []string{"import", "avatars", "--set-email", "ada@example.com", "--set-file", path}
		address := tt.argument
		if tt.origin != "" {
			runGit(t, dir, "remote", "set-url", "origin", tt.origin)
			address = string(gitmsg.ReadWorkspace(dir).Address)
		} else {
			args = append(args, tt.argument)
		}
		stdout, stderr, code := runCLI(t, dir, cacheDir, args...)
		if code != 0 {
			t.Fatalf("import avatars of %s: exit %d\n%s", address, code, stderr)
		}
		if !strings.Contains(stdout, "Stored 1 picture") {
			t.Errorf("output of %s = %q, want the stored count", address, stdout)
		}
		storeDir := site.AvatarStoreDir(cacheDir, protocol.NormalizeURL(address))
		if got, err := os.ReadFile(filepath.Join(storeDir, site.AvatarKey("ada@example.com"))); err != nil || !bytes.Equal(got, body) {
			t.Errorf("store picture of %s = %d bytes, %v", address, len(got), err)
		}
	}
}
