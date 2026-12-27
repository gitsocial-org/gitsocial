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
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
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
	if want := []string{"user", "signing", "config", "credentials", "push-remote", "cache", "remotes"}; !slices.Equal(names, want) {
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

// TestDoctor_credentialsSeverity: an s3 remote with no key pair is an error when a default push reaches it and a warning when not, by the host of its push URL; a remote whose push URL is not s3 gives no entry, also with an s3 fetch URL and as the push remote; an address that ParseS3URL refuses and a credentials file that does not parse are errors, and the file gives one entry in place of those of the hosts with no key pair.
func TestDoctor_credentialsSeverity(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	entry := func(subject, status, result, repair string) DoctorCheck {
		return DoctorCheck{Check: "credentials", Subject: subject, Status: status, Result: result, Repair: repair}
	}
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "gitsocial", "credentials.json")
	damageFile := func() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustGitIn(t, dir, "remote", "add", "forge", "https://forge.example.test/o/r")
	damageFile()
	wantChecks(t, "no s3 remote", doctorChecks(dir, cacheDir, "credentials"), entry("", DoctorOK, "no s3 remote", ""))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	mustGitIn(t, dir, "remote", "add", "bucket", "https://bucket.example.test")
	mustGitIn(t, dir, "remote", "set-url", "--push", "bucket", "s3://push.example.test/b/r")
	mustGitIn(t, dir, "remote", "add", "reader", "s3://fetch.example.test/b/r")
	mustGitIn(t, dir, "remote", "set-url", "--push", "reader", "https://forge.example.test/o/r")
	mustGitIn(t, dir, "remote", "add", "second", "s3://second.example.test/b/r")
	mustGitIn(t, dir, "config", "gitsocial.pushRemote", "bucket")
	noKeys := []DoctorCheck{
		entry("bucket", DoctorError, "no key pair for push.example.test: gitsocial push fails", "gitsocial config credentials set bucket"),
		entry("second", DoctorWarning, "no key pair for second.example.test: a push to second fails", "gitsocial config credentials set second"),
	}
	wantChecks(t, "no key pair", doctorChecks(dir, cacheDir, "credentials"), noKeys...)
	pair := objstore.Credential{AccessKey: "a", SecretKey: "s"}
	if err := objstore.WriteCredentialsFile(map[string]objstore.Credential{"push.example.test": pair}); err != nil {
		t.Fatal(err)
	}
	wantChecks(t, "one key pair", doctorChecks(dir, cacheDir, "credentials"), noKeys[1])
	if err := objstore.WriteCredentialsFile(map[string]objstore.Credential{"push.example.test": pair, "second.example.test": pair}); err != nil {
		t.Fatal(err)
	}
	wantChecks(t, "each key pair", doctorChecks(dir, cacheDir, "credentials"), entry("", DoctorOK, "a key pair for each s3 remote: bucket, second", ""))
	mustGitIn(t, dir, "remote", "add", "wrong", "s3://user:token@wrong.example.test/b?region=x")
	wantChecks(t, "a refused address", doctorChecks(dir, cacheDir, "credentials"), entry("wrong", DoctorError, "s3 URLs take no parameters: s3://wrong.example.test/b?region=x", ""))
	damageFile()
	got := doctorChecks(dir, cacheDir, "credentials")
	if len(got) != 2 || got[0].Subject != "credentials.json" || got[0].Status != DoctorError || !strings.HasPrefix(got[0].Result, "parse "+path+": ") || got[0].Repair != "" || got[1].Subject != "wrong" {
		t.Errorf("a file that does not parse = %+v, want one error of credentials.json and the refused address", got)
	}
}

// TestDoctor_credentialsOnlyOfThePushURL: a push remote with an s3 fetch URL and a local push URL needs no key pair.
func TestDoctor_credentialsOnlyOfThePushURL(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	mustGitIn(t, dir, "remote", "add", "reader", "s3://fetch.example.test/b/r")
	mustGitIn(t, dir, "remote", "set-url", "--push", "reader", bareWithCommit(t))
	mustGitIn(t, dir, "config", "gitsocial.pushRemote", "reader")
	wantChecks(t, "a local push URL", doctorChecks(dir, cacheDir, "credentials"), DoctorCheck{Check: "credentials", Status: DoctorOK, Result: "no s3 remote"})
}

// TestDoctor_credentialsOfTheEnvironment: a key pair in the environment is a key pair for each s3 remote, also with a credentials file that does not parse.
func TestDoctor_credentialsOfTheEnvironment(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	mustGitIn(t, dir, "remote", "add", "bucket", "s3://bucket.example.test/b/r")
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "a")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	want := DoctorCheck{Check: "credentials", Status: DoctorOK, Result: "a key pair for each s3 remote: bucket"}
	wantChecks(t, "a pair of the environment", doctorChecks(dir, cacheDir, "credentials"), want)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "gitsocial", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantChecks(t, "a pair of the environment and a damaged file", doctorChecks(dir, cacheDir, "credentials"), want)
}

// TestDoctor_pushRemote: the push-remote check names the remotes of a default push, and is a warning with the repair for a configured name that is no remote and for two s3 remotes with no default; with no remote it is ok for each push state.
func TestDoctor_pushRemote(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	entry := func(status, result, repair string) DoctorCheck {
		return DoctorCheck{Check: "push-remote", Status: status, Result: result, Repair: repair}
	}
	const repair = "gitsocial remote default <name>"
	wantChecks(t, "no remote", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorOK, "no remote", ""))
	mustGitIn(t, dir, "config", "gitsocial.pushRemote", "gone")
	wantChecks(t, "no remote and a stale name", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorOK, "no remote", ""))
	mustGitIn(t, dir, "config", "--unset-all", "gitsocial.pushRemote")
	mustGitIn(t, dir, "remote", "add", "origin", "https://forge.example.test/o/r")
	wantChecks(t, "origin", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorOK, "origin", ""))
	mustGitIn(t, dir, "config", "gitsocial.pushRemote", "gone")
	wantChecks(t, "stale", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorWarning, "gitsocial.pushRemote names no remote of this repository: a push goes to origin", repair))
	mustGitIn(t, dir, "config", "--unset-all", "gitsocial.pushRemote")
	mustGitIn(t, dir, "remote", "add", "second", "s3://second.example.test/b/r")
	mustGitIn(t, dir, "remote", "add", "first", "s3://first.example.test/b/r")
	wantChecks(t, "ambiguous", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorWarning, "more than one s3 remote and no default: a push goes to first", repair))
	if err := git.SetConfiguredPushRemotes(dir, []string{"second", "first"}); err != nil {
		t.Fatal(err)
	}
	wantChecks(t, "configured", doctorChecks(dir, cacheDir, "push-remote"), entry(DoctorOK, "second first", ""))
}

// TestDoctor_cache: the cache check gives the location, the size of cache.db, the items and the repositories.
func TestDoctor_cache(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	if err := cache.InsertCommits([]cache.Commit{{Hash: "aaaaaaaaaaaa", RepoURL: "https://member.example.test/o/r", Branch: "main", AuthorEmail: "ada@example.com", Message: "text", Timestamp: listTestTime}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(cacheDir, "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i, counts := range []string{"1 item, 1 repository", "1 item, 2 repositories"} {
		if err := os.MkdirAll(filepath.Join(cacheDir, "repositories", fmt.Sprint(i)), 0o755); err != nil {
			t.Fatal(err)
		}
		wantChecks(t, "cache", doctorChecks(dir, cacheDir, "cache"), DoctorCheck{Check: "cache", Status: DoctorOK, Result: cacheDir + ", " + cache.FormatBytes(info.Size()) + ", " + counts})
	}
}

// TestDoctor_remotesOnlyOfRegistrations: a fact gives a warning only for a registered fork or a member of a live list, in the order of the identities, with its kinds and the command that removes each; with no such fact the check counts the unique identities, and a failed read of the facts or of the lists is a warning.
func TestDoctor_remotesOnlyOfRegistrations(t *testing.T) {
	dir, cacheDir := doctorWorkspace(t)
	since := time.Date(2026, 1, 2, 23, 30, 0, 0, time.UTC)
	record := func(address, text string, times ...time.Time) {
		for _, at := range times {
			if err := cache.RecordNoAnswer(protocol.NormalizeURL(address), text, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	registered := func(result string) DoctorCheck {
		return DoctorCheck{Check: "remotes", Status: DoctorOK, Result: result}
	}
	wait := func(address, result, repair string) DoctorCheck {
		return DoctorCheck{Check: "remotes", Subject: string(protocol.NormalizeURL(address)), Status: DoctorWarning, Result: result, Repair: "gitsocial fetch --no-wait asks it again; " + repair}
	}
	const both, inherit, gone, other = "https://a.example.test/o/both", "https://b.example.test/o/inherit", "https://c.example.test/o/gone", "https://d.example.test/o/other"
	record(gone, "gone", since)
	wantChecks(t, "no registration", doctorChecks(dir, cacheDir, "remotes"), registered("0 forks, 0 list members"))
	if err := gitmsg.AddFork(dir, both); err != nil {
		t.Fatal(err)
	}
	follow(t, dir, "team", both, "main")
	wantChecks(t, "one registration of both kinds", doctorChecks(dir, cacheDir, "remotes"), registered("1 fork, 1 list member"))
	follow(t, dir, "reading", both, "main")
	follow(t, dir, "reading", other, "main")
	follow(t, dir, memo.InheritsListID, inherit, "main")
	wantChecks(t, "no fact of a registration", doctorChecks(dir, cacheDir, "remotes"), registered("1 fork, 3 list members"))
	record(inherit, "gone", since)
	record(both, "fetch https://user:token@a.example.test/o/both\nno route", since.In(time.FixedZone("east", 14*60*60)), since.Add(time.Hour))
	ws := gitmsg.ReadWorkspace(dir)
	ws.ForkAddresses = map[protocol.RepoID]protocol.Address{protocol.NormalizeURL(both): "https://user:token@a.example.test/o/both"}
	got := slices.DeleteFunc(Doctor(ws, cacheDir), func(c DoctorCheck) bool { return c.Check != "remotes" })
	wantChecks(t, "two facts", got,
		wait(both, "no answer since 2026-01-02, 2 tries, fork, list reading, list team: fetch https://a.example.test/o/both; no route", "gitsocial fork remove "+both+"; gitsocial social list remove reading "+both+"; gitsocial social list remove team "+both),
		wait(inherit, "no answer since 2026-01-02, 1 try, list memo-inherits: gone", "gitsocial memo inherit remove "+inherit))
	failed := func(label string, value gitmsg.Workspace, want string) {
		t.Helper()
		got := slices.DeleteFunc(Doctor(value, cacheDir), func(c DoctorCheck) bool { return c.Check != "remotes" })
		if len(got) != 1 || got[0].Status != DoctorWarning || got[0].Subject != "" || !strings.HasPrefix(got[0].Result, want) || strings.Contains(got[0].Result, "\n") || got[0].Repair != "" {
			t.Errorf("a failed read of %s = %+v, want one warning that starts with %q", label, got, want)
		}
	}
	failed("the lists", gitmsg.Workspace{Dir: filepath.Join(dir, "missing")}, "enumerate lists: ")
	cache.Reset()
	failed("the facts", ws, cache.ErrNotOpen.Error())
}
