// workspace_sign_test.go - Tests for the value of commit.gpgsign in the workspace value
package gitmsg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// TestReadWorkspace_sign: Sign is the value of commit.gpgsign as git reads a boolean, for each true and false form, the last entry of each scope, an include and a command line entry.
func TestReadWorkspace_sign(t *testing.T) {
	global := filepath.Join(t.TempDir(), "global")
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = workdir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+global, "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		return &git.ExecResult{Stdout: strings.TrimSpace(string(out))}, nil
	})
	defer restore()
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := initTestRepo(t)
	if ws := ReadWorkspace(dir); ws.Sign {
		t.Errorf("Sign with no key = true, want false")
	}
	config := filepath.Join(dir, ".git", "config")
	base, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	forms := map[string]bool{
		"true": true, "True": true, "YES": true, "on": true, "1": true, "-1": true, "2": true, "1k": true, "1K": true, "1m": true, "1g": true, "0x1": true, "0xb": true, "010": true, "+1": true, `" 1"`: true,
		"false": false, "no": false, "off": false, `""`: false, "0": false, "0k": false, "0x0": false, "00": false, "maybe": false, "1t": false, "1kk": false, `"1 "`: false, "0b1": false, "1_0": false,
		"2147483647": true, "-2147483648": true, "-2g": true, "2097151k": true,
	}
	refused := []string{"2g", "2147483648", "4294967296", "9223372036854775807", "8589934592g", "-2147483649", "-3g", "2097152k"}
	for _, value := range refused {
		forms[value] = false
	}
	for value, want := range forms {
		if err := os.WriteFile(config, append(append([]byte{}, base...), []byte("[commit]\n\tgpgsign = "+value+"\n")...), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ReadWorkspace(dir).Sign; got != want {
			t.Errorf("Sign of commit.gpgsign = %s is %v, want %v", value, got, want)
		}
		if out, err := exec.Command("git", "-C", dir, "config", "--type=bool", "commit.gpgsign").Output(); err == nil && (strings.TrimSpace(string(out)) == "true") != want {
			t.Errorf("git reads commit.gpgsign = %s as %s, the test wants %v", value, out, want)
		} else if err == nil && slices.Contains(refused, value) {
			t.Errorf("git reads commit.gpgsign = %s as %s, the test wants a value that git refuses", value, out)
		}
	}
	scopes := []struct {
		name, global, local string
		command             string
		want                bool
	}{
		{"a key with no value", "", "[commit]\n\tgpgsign\n", "", true},
		{"the global config", "[commit]\n\tgpgsign = true\n", "", "", true},
		{"the local config after the global one", "[commit]\n\tgpgsign = true\n", "[commit]\n\tgpgsign = false\n", "", false},
		{"the last entry of one file", "", "[commit]\n\tgpgsign = true\n\tgpgsign = false\n", "", false},
		{"an include after the entry", "", "[commit]\n\tgpgsign = false\n[include]\n\tpath = " + filepath.Join(t.TempDir(), "x") + "\n", "", true},
		{"a command line entry", "", "[commit]\n\tgpgsign = true\n", "false", false},
	}
	for _, s := range scopes {
		local := s.local
		if strings.Contains(local, "[include]") {
			path := strings.TrimSpace(local[strings.LastIndex(local, "= ")+2:])
			if err := os.WriteFile(path, []byte("[commit]\n\tgpgsign = yes\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(global, []byte(s.global), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config, append(append([]byte{}, base...), []byte(local)...), 0o644); err != nil {
			t.Fatal(err)
		}
		if s.command != "" {
			t.Setenv("GIT_CONFIG_COUNT", "1")
			t.Setenv("GIT_CONFIG_KEY_0", "commit.gpgsign")
			t.Setenv("GIT_CONFIG_VALUE_0", s.command)
		}
		if got := ReadWorkspace(dir).Sign; got != s.want {
			t.Errorf("Sign of %s = %v, want %v", s.name, got, s.want)
		}
	}
}

// TestSigningOf_importIsUnsigned: a write of an import is unsigned, and each other write follows Sign.
func TestSigningOf_importIsUnsigned(t *testing.T) {
	for _, c := range []struct {
		sign, imported bool
		want           git.Signing
	}{{true, false, git.Signed}, {false, false, git.Unsigned}, {true, true, git.Unsigned}, {false, true, git.Unsigned}} {
		if got := SigningOf(Workspace{Sign: c.sign}, c.imported); got != c.want {
			t.Errorf("SigningOf(Sign %v, imported %v) = %v, want %v", c.sign, c.imported, got, c.want)
		}
	}
}
