// folds_test.go - The JSON keys and the options that the folded types of social keep
package social

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestStatusJSON_unpushedKeys: the status of a workspace with a post that origin does not have gives the counts under the keys posts and lists.
func TestStatusJSON_unpushedKeys(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	if res := CreatePost(ws, "A post that origin does not have", nil); !res.Success {
		t.Fatalf("CreatePost: %s", res.Error.Message)
	}
	status := Status(ws, t.TempDir())
	if !status.Success {
		t.Fatalf("Status: %s", status.Error.Message)
	}
	data, err := json.Marshal(status.Data)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"unpushed":{"posts":1,"lists":0}`; !strings.Contains(string(data), want) {
		t.Errorf("JSON of the status = %s, want %s", data, want)
	}
}

// TestRepositoryJSON_rangeKeys: a fetched range of a repository and a month of the first fetch have the keys Start and End.
func TestRepositoryJSON_rangeKeys(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	const member = "https://forge.example/ranges/app"
	CreateList(ws, "ranges", "Ranges")
	AddRepositoryToList(ws, "ranges", member, "main", false)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_fetch_ranges (repo_url, range_start, range_end, status, fetched_at, commit_count) VALUES (?, '2026-01-01', '2026-01-31', 'complete', datetime('now'), 1)`, member)
		return err
	}); err != nil {
		t.Fatalf("insert the fetch range: %v", err)
	}
	repos := GetListRepositories(ws, "ranges", 0)
	if !repos.Success || len(repos.Data) != 1 {
		t.Fatalf("GetListRepositories = %+v", repos)
	}
	ranges, err := json.Marshal(repos.Data[0].FetchedRanges)
	if err != nil {
		t.Fatal(err)
	}
	month, err := json.Marshal(PreviousMonthRange(ws, "2026-02"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"Start":"2026-01-01","End":"2026-01-31"}`; string(ranges) != "["+want+"]" || string(month) != want {
		t.Errorf("JSON of the fetched ranges = %s and of the month = %s, want [%s] and %s", ranges, month, want, want)
	}
}

// TestFetchOptions_embedsTheCoreOptions: the options of a social fetch embed fetch.Options and declare no field with the name of one of its fields, so each option of the core fetch is an option of the social fetch.
func TestFetchOptions_embedsTheCoreOptions(t *testing.T) {
	options, core := reflect.TypeOf(FetchOptions{}), reflect.TypeOf(fetch.Options{})
	embedded, ok := options.FieldByName("Options")
	if !ok || !embedded.Anonymous || embedded.Type != core {
		t.Fatalf("FetchOptions has no embedded fetch.Options: %+v", embedded)
	}
	for i := range options.NumField() {
		if _, shadows := core.FieldByName(options.Field(i).Name); shadows {
			t.Errorf("FetchOptions declares the field %s of fetch.Options", options.Field(i).Name)
		}
	}
}

// TestFetch_keepsTheOptionsOfItsCaller: a fetch does not write the default of the core fetch into the options of its caller.
func TestFetch_keepsTheOptionsOfItsCaller(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	opts := &FetchOptions{}
	if _, res := Fetch(ws, t.TempDir(), opts); !res.Success {
		t.Fatalf("Fetch: %s", res.Error.Message)
	}
	if opts.Parallel != 0 {
		t.Errorf("Parallel of the caller after a fetch = %d, want 0 as given", opts.Parallel)
	}
}

// TestNotificationJSON_hashKey: the JSON of a social notification has the hash of its commit under the key Hash, and no key CommitHash at its top level.
func TestNotificationJSON_hashKey(t *testing.T) {
	data, err := json.Marshal(Notification{})
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	if _, old := keys["CommitHash"]; old || keys["Hash"] != "" {
		t.Errorf("JSON of a social notification = %s, want the key Hash and no key CommitHash", data)
	}
}
