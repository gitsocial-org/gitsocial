// config_read_test.go - Tests for a personal config that cannot be read
package settings

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// damagedPersonalRepo makes a personal repository whose config holds a value and then a tip that is no JSON object, and returns its path.
func damagedPersonalRepo(t *testing.T) string {
	t.Helper()
	freshPersonalRepo(t)
	if err := NewPersonalConfigBackend().Set("output.color", "never"); err != nil {
		t.Fatal(err)
	}
	path, err := PersonalRepoPath()
	if err != nil {
		t.Fatal(err)
	}
	testutil.DamageExtConfig(t, path, PersonalConfigExt)
	gitmsg.InvalidateExtConfig(path, PersonalConfigExt)
	return path
}

// TestSettingsSet_refusesAnUnreadableConfig: a setting, a fetch mode, a notification level and the move of old keys over a personal config that cannot be read give the error and write nothing.
func TestSettingsSet_refusesAnUnreadableConfig(t *testing.T) {
	path := damagedPersonalRepo(t)
	before, _ := git.ReadRef(path, "refs/gitmsg/core/config")
	writes := map[string]func() error{
		"Set":                    func() error { return NewPersonalConfigBackend().Set("output.color", "always") },
		"WriteWorkspaceMode":     func() error { return WriteWorkspaceMode("https://example.com/o/r", "full") },
		"WriteNotificationLevel": func() error { return WriteNotificationLevel("https://example.com/o/r", LevelAll, time.Now()) },
		"MoveOldWorkspaceKeys": func() error {
			_, _, err := MoveOldWorkspaceKeys(protocol.Address("https://user:token@example.com/o/r"))
			return err
		},
	}
	for name, write := range writes {
		if err := write(); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/core/config") {
			t.Errorf("%s over an unreadable config: error = %v, want the error of the read", name, err)
		}
	}
	if after, _ := git.ReadRef(path, "refs/gitmsg/core/config"); after != before {
		t.Errorf("the personal config ref moved from %s to %s", before, after)
	}
}

// TestSettingsGet_defaultOverAnUnreadableConfig: a read of a setting over a personal config that cannot be read gives no value and logs one warn line.
func TestSettingsGet_defaultOverAnUnreadableConfig(t *testing.T) {
	damagedPersonalRepo(t)
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	value, ok := NewPersonalConfigBackend().Get("output.color")
	slog.SetDefault(previous)
	if value != "" || ok {
		t.Errorf("Get(output.color) = %q, %v, want no value", value, ok)
	}
	if lines := strings.Split(strings.TrimSpace(logged.String()), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "refs/gitmsg/core/config") {
		t.Errorf("Get(output.color) logged %q, want one warn line that names refs/gitmsg/core/config", logged.String())
	}
}
