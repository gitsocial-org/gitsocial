// artifacts.go - release artifact objects under the reserved artifacts/ root.
//
// `gitsocial release artifacts push` uploads a release's files as plain bucket
// objects at artifacts/<version>/<name> (GITRELEASE.md §3.2 external storage)
// and maintains artifacts/latest.txt, the newest non-prerelease version pushed
// — a stable, forge-free resolution endpoint for install scripts. The
// artifacts/ prefix is part of the reserved root namespace: site maintenance
// never touches keys under it.
package objstore

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// ArtifactsPrefix is the reserved root prefix for release artifact objects.
	ArtifactsPrefix = "artifacts/"
	// artifactsLatestKey holds the newest non-prerelease version pushed (bare
	// semver, trailing newline).
	artifactsLatestKey = ArtifactsPrefix + "latest.txt"
)

// PushArtifactObjects uploads each named file as a plain object at
// artifacts/<version>/<name> under the remote's prefix, overwriting a previous
// push of the same version, then maintains artifacts/latest.txt:
// advance receives its current content ("" when absent) and decides whether
// the pushed version becomes the new latest. Returns whether latest.txt was
// rewritten.
func PushArtifactObjects(remoteURL string, env HelperEnv, version string, files map[string][]byte, advance func(current string) bool) (bool, error) {
	client, prefix, err := ClientForRemote(remoteURL, env)
	if err != nil {
		return false, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		key := ArtifactsPrefix + version + "/" + name
		if err := putObject(client, prefix, key, files[name], "application/octet-stream"); err != nil {
			return false, fmt.Errorf("upload %s: %w", key, err)
		}
	}
	current, err := readArtifactsLatest(client, prefix)
	if err != nil {
		return false, err
	}
	if !advance(current) {
		return false, nil
	}
	return true, writeArtifactsLatest(client, prefix, version)
}

// ReadArtifactsLatest returns the version in artifacts/latest.txt, "" when the file is absent, and the sorted versions that have one object or more under artifacts/<version>/.
func ReadArtifactsLatest(remoteURL string, env HelperEnv) (string, []string, error) {
	client, prefix, err := ClientForRemote(remoteURL, env)
	if err != nil {
		return "", nil, err
	}
	current, err := readArtifactsLatest(client, prefix)
	if err != nil {
		return "", nil, err
	}
	keys, err := client.List(prefix + ArtifactsPrefix)
	if err != nil {
		return "", nil, fmt.Errorf("list %s: %w", ArtifactsPrefix, err)
	}
	seen := map[string]bool{}
	var versions []string
	for _, key := range keys {
		version, _, ok := strings.Cut(strings.TrimPrefix(key, prefix+ArtifactsPrefix), "/")
		if ok && version != "" && !seen[version] {
			seen[version] = true
			versions = append(versions, version)
		}
	}
	sort.Strings(versions)
	return current, versions, nil
}

// WriteArtifactsLatest writes a version to artifacts/latest.txt, and deletes the file when the version is "".
func WriteArtifactsLatest(remoteURL string, env HelperEnv, version string) error {
	client, prefix, err := ClientForRemote(remoteURL, env)
	if err != nil {
		return err
	}
	if version == "" {
		if err := client.Delete(prefix + artifactsLatestKey); err != nil {
			return fmt.Errorf("delete %s: %w", artifactsLatestKey, err)
		}
		return nil
	}
	return writeArtifactsLatest(client, prefix, version)
}

// readArtifactsLatest returns the trimmed content of artifacts/latest.txt, "" when it is absent.
func readArtifactsLatest(client *Client, prefix string) (string, error) {
	current, err := client.Get(prefix + artifactsLatestKey)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return "", fmt.Errorf("read %s: %w", artifactsLatestKey, err)
	}
	return strings.TrimSpace(string(current)), nil
}

// writeArtifactsLatest uploads a version with a trailing newline to artifacts/latest.txt.
func writeArtifactsLatest(client *Client, prefix, version string) error {
	if err := putObject(client, prefix, artifactsLatestKey, []byte(version+"\n"), "text/plain; charset=utf-8"); err != nil {
		return fmt.Errorf("upload %s: %w", artifactsLatestKey, err)
	}
	return nil
}
