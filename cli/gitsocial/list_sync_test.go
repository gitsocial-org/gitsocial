// list_sync_test.go - The lists of the workspace reach the cache at each workspace sync
package main

import "testing"

// TestCLI_listNameAfterASync: a list that is made after a sync is found by its name at the next command that syncs.
func TestCLI_listNameAfterASync(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "post", "hello")
	mustRunCLI(t, dir, cacheDir, "review", "pr", "list")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "team", "--name", "Mates")
	mustRunCLI(t, dir, cacheDir, "social", "timeline", "--list", "Mates")
}

// TestCLI_listOfASecondClone: a second clone that shares the cache finds its list by name in its first command.
func TestCLI_listOfASecondClone(t *testing.T) {
	source, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, source, cacheDir, "social", "list", "create", "team", "--name", "Mates")
	var clones [2]string
	for i := range clones {
		clones[i] = t.TempDir()
		runGit(t, clones[i], "clone", "-q", source, ".")
		runGit(t, clones[i], "fetch", "-q", "origin", "refs/gitmsg/*:refs/gitmsg/*")
	}
	mustRunCLI(t, clones[0], cacheDir, "social", "timeline", "--list", "Mates")
	mustRunCLI(t, clones[1], cacheDir, "social", "timeline", "--list", "Mates")
}
