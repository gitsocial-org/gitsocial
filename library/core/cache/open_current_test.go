// open_current_test.go - Tests of the open that neither creates nor reseeds a cache
package cache

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// dirState lists each file of a directory with the digest of its bytes, "absent" for no directory.
func dirState(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "absent"
	}
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var lines []string
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		lines = append(lines, fmt.Sprintf("%s %x", e.Name(), sha256.Sum256(data)))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestOpenCurrent_neverCreatesNorReseeds: no directory, an empty directory, an older and a newer file and a held lock give false and change no file; a file of the present version opens.
func TestOpenCurrent_neverCreatesNorReseeds(t *testing.T) {
	Reset()
	defer Reset()
	absent := filepath.Join(t.TempDir(), "absent")
	older, newer, current := t.TempDir(), t.TempDir(), t.TempDir()
	seedCacheFile(t, older, schemaVersion-1, `CREATE TABLE legacy_marker (id INTEGER PRIMARY KEY); INSERT INTO legacy_marker (id) VALUES (1);`)
	seedCacheFile(t, newer, schemaVersion+1, "")
	if err := Open(current); err != nil {
		t.Fatalf("Open: %v", err)
	}
	Reset()
	held, err := takeLock(filepath.Join(current, "cache.lock"), true, true)
	if err != nil || held == nil {
		t.Fatalf("hold the lock: %v", err)
	}
	for _, c := range []struct {
		name, dir string
		wantErr   bool
	}{
		{"no directory", absent, false},
		{"an empty directory", t.TempDir(), false},
		{"an older file", older, true},
		{"a newer file", newer, true},
		{"a held lock", current, true},
	} {
		before := dirState(t, c.dir)
		ok, err := OpenCurrent(c.dir)
		if ok || (err != nil) != c.wantErr {
			t.Errorf("%s: OpenCurrent = %v, %v; want false and an error %v", c.name, ok, err, c.wantErr)
		}
		if DB() != nil {
			t.Errorf("%s: the cache is open", c.name)
		}
		if after := dirState(t, c.dir); after != before {
			t.Errorf("%s: the directory changed:\n%s\nwant\n%s", c.name, after, before)
		}
	}
	closeLock(held)
	if ok, err := OpenCurrent(current); !ok || err != nil || DB() == nil {
		t.Errorf("present version: OpenCurrent = %v, %v, want an open cache", ok, err)
	}
	if ok, err := OpenCurrent(older); !ok || err != nil {
		t.Errorf("an open cache: OpenCurrent = %v, %v, want true", ok, err)
	}
}
