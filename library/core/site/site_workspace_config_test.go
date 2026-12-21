// site_workspace_config_test.go - The workspace site config round trip: every json key survives the writer and the reader.
package site

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// siteConfigJSONKeys lists the json tag names SiteCustomization declares, less avatarManifest and verified, which only the push sets.
func siteConfigJSONKeys() []string {
	t := reflect.TypeOf(SiteCustomization{})
	keys := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		if tag, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); tag != "avatarManifest" && tag != "verified" {
			keys = append(keys, tag)
		}
	}
	sort.Strings(keys)
	return keys
}

// sortedKeys returns a map's keys in order.
func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestWorkspaceSiteCustomizationRoundTrip checks that a full customization survives the one-key writer and the reader with every key intact.
func TestWorkspaceSiteCustomizationRoundTrip(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })

	want := SiteCustomization{
		Title:            "Thread Demo",
		Accent:           "#0a7",
		AccentDark:       "#0dd",
		Favicon:          "favicon.png",
		Image:            "og-card.png",
		URL:              "https://example.com/",
		Description:      "A demo site",
		Publish:          "true",
		Pages:            "true",
		ForkPullRequests: "true",
		ObjectStore:      "false",
		FilesInclude:     "*.txt",
		FilesExclude:     "secret/*",
	}
	for _, key := range SiteKeys() {
		if _, err := SetWorkspaceSiteValue(gitmsg.ReadWorkspace(workdir), key, SiteValue(want, key)); err != nil {
			t.Fatalf("SetWorkspaceSiteValue(%s) error = %v", key, err)
		}
	}
	got, err := ReadWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir))
	if err != nil {
		t.Fatalf("ReadWorkspaceSiteCustomization() error = %v", err)
	}
	if got != want {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}

	keys := siteConfigJSONKeys()
	config, err := gitmsg.ReadExtConfig(workdir, "core")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	stored, _ := config[coreConfigSiteKey].(map[string]interface{})
	if diff := sortedKeys(stored); !reflect.DeepEqual(diff, keys) {
		t.Errorf("stored site sub-object keys = %v, want %v", diff, keys)
	}

	// The published site-config.json artifact carries the same key set.
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var artifact map[string]interface{}
	if err := json.Unmarshal(data, &artifact); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if diff := sortedKeys(artifact); !reflect.DeepEqual(diff, keys) {
		t.Errorf("%s keys = %v, want %v", siteCustomizationKey, diff, keys)
	}
}

// TestWriteSiteCustomization_refusesAnUnreadableConfig checks that a write over a core config that cannot be read gives the error and writes nothing, and that the read gives the error.
func TestWriteSiteCustomization_refusesAnUnreadableConfig(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })
	ws := gitmsg.ReadWorkspace(workdir)
	if _, err := SetWorkspaceSiteValue(ws, "title", "Kept"); err != nil {
		t.Fatalf("SetWorkspaceSiteValue() error = %v", err)
	}
	testutil.DamageExtConfig(t, workdir, "core")
	gitmsg.InvalidateExtConfig(workdir, "core")
	before := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/core/config"))
	if _, err := SetWorkspaceSiteValue(ws, "title", "Other"); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/core/config") {
		t.Errorf("SetWorkspaceSiteValue() over an unreadable config error = %v, want the error of the read", err)
	}
	if _, err := ReadWorkspaceSiteCustomization(ws); err == nil {
		t.Error("ReadWorkspaceSiteCustomization() over an unreadable config gave no error")
	}
	if after := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/core/config")); after != before {
		t.Errorf("the core config ref moved from %s to %s", before, after)
	}
}

// keyExistsIn reports whether the bucket holds a key.
func keyExistsIn(bucket *membucket.Bucket, key string) bool {
	_, ok := bucket.Object(key)
	return ok
}

// TestRebuild_unreadableConfigNamesTheCause checks that a site pass over a config commit of the bucket that cannot be read writes nothing: the site step gives the cause as its error and logs nothing, and the hook of the helper logs one warn line.
func TestRebuild_unreadableConfigNamesTheCause(t *testing.T) {
	for _, path := range []string{"rebuild", "hook"} {
		t.Run(path, func(t *testing.T) {
			workdir, err := testutil.NewRepoTemplate()
			if err != nil {
				t.Fatalf("NewRepoTemplate() error = %v", err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(workdir) })
			if _, err := SetWorkspaceSiteValue(gitmsg.ReadWorkspace(workdir), "publish", "true"); err != nil {
				t.Fatal(err)
			}
			good := testutil.Must(git.ExecGit(workdir, []string{"rev-parse", "refs/gitmsg/core/config"})).Stdout
			testutil.DamageExtConfig(t, workdir, "core")
			damaged := testutil.Must(git.ExecGit(workdir, []string{"rev-parse", "refs/gitmsg/core/config"})).Stdout
			// The workspace keeps its good config, so only the bucket holds the damaged commit.
			if err := git.WriteRef(workdir, "refs/gitmsg/core/config", good); err != nil {
				t.Fatal(err)
			}
			gitmsg.InvalidateExtConfig(workdir, "core")
			bucket := membucket.New()
			bucket.Seed("refs/gitmsg/core/config", []byte(damaged+"\n"))
			bucket.Seed(siteVersionKey, []byte("1"))
			srv := httptest.NewServer(bucket)
			t.Cleanup(srv.Close)
			t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
			t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
			var lines []string
			progress := func(phase string, _, _ int) { lines = append(lines, phase) }
			var logged bytes.Buffer
			previous := slog.Default()
			log.Init(log.Config{Level: log.ParseLevel("warn"), Output: &logged})
			gitDir := filepath.Join(workdir, ".git")
			published := false
			if path == "rebuild" {
				published, _, _, err = Rebuild(gitmsg.ReadWorkspace(workdir), "s3://"+strings.TrimPrefix(srv.URL, "http://")+"/b/", objstore.HelperEnv{GitDir: gitDir}, t.TempDir(), objstore.SiteOverride{}, progress, nil, nil, false)
			} else {
				client, clientErr := objstore.NewClient(objstore.Config{Endpoint: srv.URL, Bucket: "b", Region: "us-east-1", AccessKey: "k", SecretKey: "s", PathStyle: true})
				if clientErr != nil {
					t.Fatal(clientErr)
				}
				refs := map[string]string{"refs/gitmsg/core/config": damaged}
				PostPushMaintenance(gitmsg.Workspace{}, objstore.PushOutcome{Client: client, GitDir: gitDir, Refs: refs, Updates: refs, ManifestOK: true, Progress: progress}, "", nil, nil)
			}
			log.Init(log.Config{Level: log.ParseLevel("info")})
			slog.SetDefault(previous)
			// The site step gives the cause to its caller, which prints it; the hook logs it, so a push shows it one time each.
			wantErr, wantWarn := path == "rebuild", 0
			if path == "hook" {
				wantWarn = 1
			}
			if published || (err != nil) != wantErr || (err != nil && !strings.Contains(err.Error(), "refs/gitmsg/core/config")) || len(lines) > 1 || strings.Contains(strings.Join(lines, "\n"), "config site set") {
				t.Errorf("the %s pass = %v, %v with the lines %q, want no site, the cause as an error of the site step and no command", path, published, err, lines)
			}
			if n := strings.Count(logged.String(), "level=WARN"); n != wantWarn || (wantWarn == 1 && !strings.Contains(logged.String(), "refs/gitmsg/core/config")) {
				t.Errorf("the %s pass logged %q, want %d warn lines with the cause", path, logged.String(), wantWarn)
			}
			if version, _ := bucket.Object(siteVersionKey); version != "1" || keyExistsIn(bucket, "index.html") {
				t.Errorf("the %s pass wrote the shell over a config that cannot be read", path)
			}
		})
	}
}

// TestRebuild_headBeforeThePass checks that the site step writes the bucket HEAD of the default branch of the workspace before the pass, so the code index of the same pass reads it, and that a bucket with no publish or with no such branch, as after a push with --no-code, gets no HEAD write.
func TestRebuild_headBeforeThePass(t *testing.T) {
	cases := []struct {
		name, publish  string
		bucketHasTrunk bool
	}{{"publishtrue", "true", true}, {"publishfalse", "false", true}, {"bucketWithNoDefaultBranch", "true", false}}
	for _, c := range cases {
		publish := c.publish
		t.Run(c.name, func(t *testing.T) {
			workdir, err := testutil.NewRepoTemplate()
			if err != nil {
				t.Fatalf("NewRepoTemplate() error = %v", err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(workdir) })
			if _, err := SetWorkspaceSiteValue(gitmsg.ReadWorkspace(workdir), "publish", publish); err != nil {
				t.Fatal(err)
			}
			testutil.Must(git.ExecGit(workdir, []string{"switch", "-q", "-c", "trunk"}))
			testutil.Must(git.CreateCommit(workdir, git.CommitOptions{Message: "trunk commit", AllowEmpty: true}))
			testutil.Must(git.ExecGit(workdir, []string{"update-ref", "refs/remotes/origin/trunk", "trunk"}))
			testutil.Must(git.ExecGit(workdir, []string{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"}))
			bucket := membucket.New()
			refs := []string{"refs/gitmsg/core/config", "refs/heads/main"}
			if c.bucketHasTrunk {
				refs = append(refs, "refs/heads/trunk")
			}
			for _, ref := range refs {
				sha := strings.TrimSpace(testutil.Must(git.ExecGit(workdir, []string{"rev-parse", ref})).Stdout)
				bucket.Seed(ref, []byte(sha+"\n"))
			}
			bucket.Seed("HEAD", []byte("ref: refs/heads/main\n"))
			srv := httptest.NewServer(bucket)
			t.Cleanup(srv.Close)
			t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
			t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
			published, _, _, err := Rebuild(gitmsg.ReadWorkspace(workdir), "s3://"+strings.TrimPrefix(srv.URL, "http://")+"/b/", objstore.HelperEnv{GitDir: filepath.Join(workdir, ".git")}, t.TempDir(), objstore.SiteOverride{}, nil, nil, nil, false)
			if err != nil || published != (publish == "true") {
				t.Fatalf("Rebuild = %v, %v, want published %s", published, err, publish)
			}
			head, _ := bucket.Object("HEAD")
			if publish == "false" || !c.bucketHasTrunk {
				if head != "ref: refs/heads/main\n" {
					t.Errorf("the bucket HEAD = %q after a step with no publish or a bucket with no default branch, want no write", head)
				}
				return
			}
			if head != "ref: refs/heads/trunk\n" {
				t.Errorf("the bucket HEAD = %q, want the default branch of the workspace", head)
			}
			client, err := objstore.NewClient(objstore.Config{Endpoint: srv.URL, Bucket: "b", Region: "us-east-1", AccessKey: "k", SecretKey: "s", PathStyle: true})
			if err != nil {
				t.Fatal(err)
			}
			if got := codeBranchCounts(t, client); got["trunk"] != 2 || got["main"] != 0 {
				t.Errorf("the code index by branch = %v, want trunk 2 by the HEAD of the same pass", got)
			}
		})
	}
}
