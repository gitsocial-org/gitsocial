// config_read_test.go - Tests for a config ref that cannot be read
package gitmsg

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// removeConfigTipObject writes a config of an extension and removes the loose object of its tip, so the ref names a commit that git cannot read.
func removeConfigTipObject(t *testing.T, dir, ext string) {
	t.Helper()
	if err := WriteExtConfig(dir, ext, map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	full, err := git.ExecGit(dir, []string{"rev-parse", extConfigRef(ext)})
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(full.Stdout)
	path, err := git.ExecGit(dir, []string{"rev-parse", "--path-format=absolute", "--git-path", "objects/" + hash[:2] + "/" + hash[2:]})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(strings.TrimSpace(path.Stdout)); err != nil {
		t.Fatalf("remove the loose object of the config tip: %v", err)
	}
	InvalidateExtConfig(dir, ext)
}

// damagedConfigDirs returns a repository whose social config tip has a message that is no JSON object, and one whose tip object is absent.
func damagedConfigDirs(t *testing.T) map[string]string {
	t.Helper()
	text := initTestRepo(t)
	if err := WriteExtConfig(text, "social", map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	testutil.DamageExtConfig(t, text, "social")
	InvalidateExtConfig(text, "social")
	absent := initTestRepo(t)
	removeConfigTipObject(t, absent, "social")
	return map[string]string{"text tip": text, "absent tip object": absent}
}

// TestReadExtConfig_unreadableIsAnError: a tip whose message is no JSON object and a tip whose commit cannot be read give no config and an error that names the config ref.
func TestReadExtConfig_unreadableIsAnError(t *testing.T) {
	t.Parallel()
	for name, dir := range damagedConfigDirs(t) {
		config, err := ReadExtConfig(dir, "social")
		if config != nil || err == nil || !strings.Contains(err.Error(), "refs/gitmsg/social/config") {
			t.Errorf("%s: ReadExtConfig() = %v, %v, want no config and an error that names refs/gitmsg/social/config", name, config, err)
		}
	}
	dir := damagedConfigDirs(t)["text tip"]
	if _, err := ReadExtConfig(dir, "social"); err == nil || !strings.Contains(err.Error(), "documentation/CLI.md") || strings.Contains(err.Error(), "^") {
		t.Errorf("ReadExtConfig() of a text tip error = %v, want the place of the repair and no command that fails for a root tip", err)
	}
}

// breakConfigRefFile writes a config of an extension and then puts text into its ref file, as a crash can leave it.
func breakConfigRefFile(t *testing.T, dir, ext, text string) {
	t.Helper()
	testutil.SkipWithoutFilesRefBackend(t, dir)
	if err := WriteExtConfig(dir, ext, map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	path, err := git.ExecGit(dir, []string{"rev-parse", "--path-format=absolute", "--git-path", extConfigRef(ext)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strings.TrimSpace(path.Stdout), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	InvalidateExtConfig(dir, ext)
}

// TestReadExtConfig_brokenRefIsAnError: a config ref file that is empty or holds no hash is an error that names the ref, not a missing config.
func TestReadExtConfig_brokenRefIsAnError(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"empty": "", "garbage": "garbage\n"} {
		dir := initTestRepo(t)
		breakConfigRefFile(t, dir, "social", text)
		if config, err := ReadExtConfig(dir, "social"); config != nil || err == nil || !strings.Contains(err.Error(), "refs/gitmsg/social/config") {
			t.Errorf("%s ref file: ReadExtConfig() = %v, %v, want an error that names refs/gitmsg/social/config", name, config, err)
		}
		if got := GetExtBranch(dir, "social"); got != "gitmsg/social" {
			t.Errorf("%s ref file: GetExtBranch() = %q, want the default", name, got)
		}
	}
}

// TestConfigReaders_warnAgainAfterARepair: a config that is damaged, repaired and damaged again in one process logs a warn line for each damage.
func TestConfigReaders_warnAgainAfterARepair(t *testing.T) {
	dir := initTestRepo(t)
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(previous)
	for range 2 {
		good := testutil.DamageExtConfig(t, dir, "social")
		InvalidateExtConfig(dir, "social")
		ReadExtConfigOrNone(dir, "social")
		if err := git.WriteRef(dir, extConfigRef("social"), good); err != nil {
			t.Fatal(err)
		}
		InvalidateExtConfig(dir, "social")
		if config := ReadExtConfigOrNone(dir, "social"); config["branch"] != "gitmsg/posts" {
			t.Fatalf("ReadExtConfigOrNone() after the repair = %v, want the config", config)
		}
	}
	if n := strings.Count(logged.String(), "level=WARN"); n != 2 {
		t.Errorf("two damages logged %d warn lines, want 2:\n%s", n, logged.String())
	}
}

// TestConfigRepair_holdsAfterAFetch: a repair that moves the ref back to its parent is undone by the next fetch when the remote has the damaged tip, and a new commit of the good config on top of the damaged tip, pushed, holds in each clone.
func TestConfigRepair_holdsAfterAFetch(t *testing.T) {
	t.Parallel()
	work, other := newSharedRemote(t)
	ref := extConfigRef("social")
	push := func() { mustGit(t, work, "push", "-q", "origin", "refs/gitmsg/*:refs/gitmsg/*") }
	if err := WriteExtConfig(work, "social", map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	push()
	testutil.DamageExtConfig(t, work, "social")
	push()
	mustGit(t, work, "update-ref", ref, ref+"^")
	if err := FetchStateRefs(work, "origin"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadExtConfig(work, "social"); err == nil {
		t.Fatal("the move of the ref to its parent held after a fetch, want the fetch to take the damaged tip again")
	}
	good, err := git.ExecGit(work, []string{"log", "-1", "--format=%B", ref + "^"})
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := git.ExecGit(work, []string{"commit-tree", git.EmptyTreeHash, "-p", ref, "-m", good.Stdout})
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, work, "update-ref", ref, strings.TrimSpace(repaired.Stdout))
	push()
	for name, dir := range map[string]string{"workspace": work, "second clone": other} {
		if err := FetchStateRefs(dir, "origin"); err != nil {
			t.Fatal(err)
		}
		if config, err := ReadExtConfig(dir, "social"); err != nil || config["branch"] != "gitmsg/posts" {
			t.Errorf("%s after the repair and a fetch: ReadExtConfig() = %v, %v, want the good config", name, config, err)
		}
	}
}

// TestReadExtConfig_failedReadIsNotStored: after a repair of the ref, the next read in the same process gives the config.
func TestReadExtConfig_failedReadIsNotStored(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/posts"}); err != nil {
		t.Fatal(err)
	}
	parent := testutil.DamageExtConfig(t, dir, "social")
	InvalidateExtConfig(dir, "social")
	if _, err := ReadExtConfig(dir, "social"); err == nil {
		t.Fatal("ReadExtConfig() of the damaged config gave no error")
	}
	if err := git.WriteRef(dir, extConfigRef("social"), parent); err != nil {
		t.Fatal(err)
	}
	if config, err := ReadExtConfig(dir, "social"); err != nil || config["branch"] != "gitmsg/posts" {
		t.Errorf("ReadExtConfig() after the repair = %v, %v, want the config", config, err)
	}
}

// TestSetExtConfigValue_refusesAnUnreadableConfig: a set and a delete over a config that cannot be read give the error and write nothing.
func TestSetExtConfigValue_refusesAnUnreadableConfig(t *testing.T) {
	t.Parallel()
	for name, dir := range damagedConfigDirs(t) {
		before, _ := git.ReadRef(dir, extConfigRef("social"))
		if err := SetExtConfigValue(dir, "social", "note", "x"); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/social/config") {
			t.Errorf("%s: SetExtConfigValue() error = %v, want the error of the read", name, err)
		}
		if err := DeleteExtConfigKey(dir, "social", "branch"); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/social/config") {
			t.Errorf("%s: DeleteExtConfigKey() error = %v, want the error of the read", name, err)
		}
		if after, _ := git.ReadRef(dir, extConfigRef("social")); after != before {
			t.Errorf("%s: the config ref moved from %s to %s", name, before, after)
		}
	}
}

// TestConfigReaders_defaultOverAnUnreadableConfig: each reader of a config that cannot be read gives its default, and two reads log one warn line that names the config ref.
func TestConfigReaders_defaultOverAnUnreadableConfig(t *testing.T) {
	readers := map[string]func(dir string) string{
		"GetExtConfigValue": func(dir string) string {
			value, ok := GetExtConfigValue(dir, "social", "branch")
			if value != "" || ok {
				return "a value"
			}
			return ""
		},
		"ListExtConfig": func(dir string) string {
			if items := ListExtConfig(dir, "social"); items != nil {
				return "items"
			}
			return ""
		},
		"GetExtBranch": func(dir string) string {
			if branch := GetExtBranch(dir, "social"); branch != "gitmsg/social" {
				return branch
			}
			return ""
		},
		"IsExtInitialized": func(dir string) string {
			if IsExtInitialized(dir, "social") {
				return "initialized"
			}
			return ""
		},
	}
	for name, read := range readers {
		for form, dir := range damagedConfigDirs(t) {
			var logged bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
			got := read(dir)
			read(dir)
			slog.SetDefault(previous)
			if got != "" {
				t.Errorf("%s over a %s = %s, want the default", name, form, got)
			}
			lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
			if len(lines) != 1 || !strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], "refs/gitmsg/social/config") {
				t.Errorf("%s over a %s logged %q, want one warn line that names refs/gitmsg/social/config", name, form, logged.String())
			}
		}
	}
}
