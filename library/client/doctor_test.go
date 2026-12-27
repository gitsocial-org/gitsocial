// doctor_test.go - Tests for the checks of the setup of a workspace
package client

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// doctorWorkspace makes a workspace with one commit and no remote, an open cache, an empty config directory and no key pair in the environment, and returns it with the cache directory.
func doctorWorkspace(t *testing.T) (string, string) {
	t.Helper()
	dir, cacheDir := waitWorkspace(t), t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"GITSOCIAL_PERSONAL_REPO", "GITSOCIAL_S3_ACCESS_KEY", "GITSOCIAL_S3_SECRET_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		t.Setenv(name, "")
	}
	return dir, cacheDir
}

// doctorChecks runs Doctor on the present state of the workspace and returns the entries of one check.
func doctorChecks(dir, cacheDir, check string) []DoctorCheck {
	return slices.DeleteFunc(Doctor(gitmsg.ReadWorkspace(dir), cacheDir), func(c DoctorCheck) bool { return c.Check != check })
}

// wantChecks fails the test when the entries differ from the wanted ones.
func wantChecks(t *testing.T, label string, got []DoctorCheck, want ...DoctorCheck) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", label, got, want)
	}
}

// filesUnder returns the content of each file under the directories by its path.
func filesUnder(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			files[path] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// cacheTables returns the rows of each table of the open cache as text.
func cacheTables(t *testing.T) map[string]string {
	t.Helper()
	tables, err := cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		names, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
		if err != nil {
			return nil, err
		}
		out := map[string]string{}
		for names.Next() {
			var name string
			if err := names.Scan(&name); err != nil {
				return nil, err
			}
			out[name] = ""
		}
		for name := range out {
			rows, err := db.Query(`SELECT * FROM "` + name + `"`)
			if err != nil {
				return nil, err
			}
			columns, err := rows.Columns()
			if err != nil {
				return nil, err
			}
			values := make([]any, len(columns))
			for i := range values {
				values[i] = new(sql.RawBytes)
			}
			for rows.Next() {
				if err := rows.Scan(values...); err != nil {
					return nil, err
				}
				for _, value := range values {
					out[name] += fmt.Sprintf("%q|", *value.(*sql.RawBytes))
				}
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

// TestDoctor_changesNothing: over a workspace with remotes, a fork, a list, a fact, a key pair and a signing key, Doctor changes no ref, no cache row and no file, adds one object, the test signature, and starts no git process that names a remote or asks one.
func TestDoctor_changesNothing(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	testutil.SSHSigner(t, dir, "")
	mustGitIn(t, dir, "remote", "add", "origin", "https://origin.example.test/o/r")
	mustGitIn(t, dir, "remote", "add", "bucket", "s3://bucket.example.test/b/r")
	follow(t, dir, "team", "https://member.example.test/o/r", "main")
	if err := gitmsg.AddFork(dir, "https://fork.example.test/o/r"); err != nil {
		t.Fatal(err)
	}
	if err := cache.RecordNoAnswer(protocol.NormalizeURL("https://fork.example.test/o/r"), "gone", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := objstore.WriteCredentialsFile(map[string]objstore.Credential{"bucket.example.test": {AccessKey: "a", SecretKey: "s"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.EnsurePersonalRepo(); err != nil {
		t.Fatal(err)
	}
	ws := gitmsg.ReadWorkspace(dir)
	configHome := os.Getenv("XDG_CONFIG_HOME")
	files, rows, refs := filesUnder(t, dir, configHome), cacheTables(t), testutil.Must(git.RefTips(dir))
	var mu sync.Mutex
	var commands []string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		mu.Lock()
		commands = append(commands, strings.Join(args, " "))
		mu.Unlock()
		return git.DefaultExec(ctx, workdir, args)
	})
	checks := Doctor(ws, cacheDir)
	restore()
	if len(checks) == 0 || len(commands) == 0 {
		t.Fatalf("Doctor() = %+v with %d git processes, want the report of the workspace", checks, len(commands))
	}
	for _, command := range commands {
		verb, _, _ := strings.Cut(command, " ")
		if strings.Contains(command, "example.test") || slices.Contains([]string{"fetch", "push", "pull", "clone", "ls-remote", "remote"}, verb) {
			t.Errorf("git %s asks a remote", command)
		}
	}
	if got := testutil.Must(git.RefTips(dir)); got != refs {
		t.Errorf("refs = %s\nwant %s", got, refs)
	}
	if got := cacheTables(t); !maps.Equal(got, rows) {
		t.Errorf("cache rows = %v\nwant %v", got, rows)
	}
	var added []string
	after := filesUnder(t, dir, configHome)
	for path, content := range after {
		if before, ok := files[path]; !ok {
			added = append(added, path)
		} else if before != content {
			t.Errorf("%s has another content", path)
		}
	}
	if len(after) != len(files)+1 || len(added) != 1 || !strings.HasPrefix(added[0], filepath.Join(dir, ".git", "objects")) {
		t.Errorf("new files = %v, %d files of %d, want the object of the test signature alone", added, len(after), len(files))
	}
}

// TestDoctor_eachCheckHasALine: each check gives one entry in a workspace with no problem, in a fixed order.
func TestDoctor_eachCheckHasALine(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	checks := Doctor(gitmsg.ReadWorkspace(dir), cacheDir)
	names := make([]string, 0, len(checks))
	for _, c := range checks {
		names = append(names, c.Check)
		if c.Status != DoctorOK || c.Subject != "" || c.Result == "" || c.Repair != "" {
			t.Errorf("entry of a workspace with no problem = %+v, want an ok result alone", c)
		}
	}
	if want := []string{"user", "signing", "config"}; !slices.Equal(names, want) {
		t.Errorf("checks = %v, want %v", names, want)
	}
}

// TestDoctor_userAndSigning: the user check gives the email, and the signing check gives off, the pass of the test signature, or the error of a key that is locked on one line.
func TestDoctor_userAndSigning(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	wantChecks(t, "user", doctorChecks(dir, cacheDir, "user"), DoctorCheck{Check: "user", Status: DoctorOK, Result: "test@test.com"})
	wantChecks(t, "signing off", doctorChecks(dir, cacheDir, "signing"), DoctorCheck{Check: "signing", Status: DoctorOK, Result: "off"})
	testutil.SSHSigner(t, dir, "")
	wantChecks(t, "signing on", doctorChecks(dir, cacheDir, "signing"), DoctorCheck{Check: "signing", Status: DoctorOK, Result: "the test signature passed"})
	testutil.SSHSigner(t, dir, "secret")
	got := doctorChecks(dir, cacheDir, "signing")
	if len(got) != 1 || got[0].Status != DoctorError || !strings.Contains(got[0].Result, git.ErrSign.Error()+": "+git.SignHint) || strings.Contains(got[0].Result, "\n") || got[0].Subject+got[0].Repair != "" {
		t.Errorf("signing with a locked key = %+v, want one error on one line with the hint", got)
	}
}

// TestDoctor_signingNeedsTheUser: with no user.email the user check is an error with its repair, and the signing check writes no test signature, also with a key that is locked.
func TestDoctor_signingNeedsTheUser(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	testutil.SSHSigner(t, dir, "secret")
	mustGitIn(t, dir, "config", "--unset", "user.email")
	wantChecks(t, "user", doctorChecks(dir, cacheDir, "user"), DoctorCheck{Check: "user", Status: DoctorError, Result: "no user.email", Repair: "git config user.email <email>"})
	wantChecks(t, "signing", doctorChecks(dir, cacheDir, "signing"), DoctorCheck{Check: "signing", Status: DoctorOK, Result: "skipped, no user.email"})
}

// TestDoctor_configCheck: a ref that does not exist is not initialized and no problem, and each ref that cannot be read, that of the personal repository included, gives one error with the name of the ref and no ok entry.
func TestDoctor_configCheck(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	ok := func(result string) DoctorCheck {
		return DoctorCheck{Check: "config", Status: DoctorOK, Result: result}
	}
	wantChecks(t, "no config", doctorChecks(dir, cacheDir, "config"), ok("initialized: none; not initialized: core, social, pm, review, release, memo; personal repository: none"))
	for _, ext := range []string{"social", "pm"} {
		if err := gitmsg.WriteExtConfig(dir, ext, map[string]interface{}{}); err != nil {
			t.Fatal(err)
		}
	}
	personal := testutil.Must(settings.EnsurePersonalRepo())
	wantChecks(t, "two configs", doctorChecks(dir, cacheDir, "config"), ok("initialized: social, pm; not initialized: core, review, release, memo; personal repository: yes"))
	for _, ext := range []string{"core", "review", "release", "memo"} {
		if err := gitmsg.WriteExtConfig(dir, ext, map[string]interface{}{}); err != nil {
			t.Fatal(err)
		}
	}
	wantChecks(t, "each config", doctorChecks(dir, cacheDir, "config"), ok("initialized: core, social, pm, review, release, memo; not initialized: none; personal repository: yes"))
	mustGitIn(t, personal, "config", "user.name", "Ada")
	mustGitIn(t, personal, "config", "user.email", "ada@example.com")
	testutil.DamageExtConfig(t, dir, "pm")
	gitmsg.InvalidateExtConfig(dir, "pm")
	testutil.DamageExtConfig(t, personal, "core")
	gitmsg.InvalidateExtConfig(personal, "core")
	got := doctorChecks(dir, cacheDir, "config")
	if len(got) != 2 || got[0].Subject != "pm" || got[1].Subject != "personal" {
		t.Fatalf("two damaged configs = %+v, want one entry for pm and one for personal", got)
	}
	for i, ref := range []string{"refs/gitmsg/pm/config", "refs/gitmsg/core/config"} {
		if got[i].Status != DoctorError || !strings.HasPrefix(got[i].Result, ref+" holds no JSON object: ") || got[i].Repair != "" {
			t.Errorf("entry %d = %+v, want an error that names %s", i, got[i], ref)
		}
	}
}
