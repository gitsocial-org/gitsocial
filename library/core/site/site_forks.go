// site_forks.go - the fork pull request area: one pack per open fork head and the manifest that lists them
package site

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// ForkPull is one open pull request of a registered fork: the fork URL, the fork bare repository, the head sha or "", the review commit shas.
type ForkPull struct {
	Repo      protocol.RepoID
	Dir, Head string
	Commits   []string
}

// ForkPullSource returns the open fork pull requests of the workspace; a nil source has none.
type ForkPullSource func() ([]ForkPull, error)

// ForkPullArea reports the fork pull request area after a pass: the pull requests it lists and the bytes of the packs the manifest names.
type ForkPullArea struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

const (
	// siteForksPrefix holds everything of the fork pull requests, and nothing else in the bucket changes for them.
	siteForksPrefix = ".gitsocial/forks/"
	// siteForksManifestKey lists the open fork pull requests and the pack of each head; written last.
	siteForksManifestKey = siteForksPrefix + "manifest.json"
	// siteForksPackPrefix holds one immutable pack per open head, named as git names it.
	siteForksPackPrefix = siteForksPrefix + "pack/"
	// siteForksLockKey is the marker the owner puts to freeze the area: while it exists the push writes and deletes nothing there.
	siteForksLockKey = siteForksPrefix + "lock"
	// siteForksVersion is the manifest schema version; another version reads as absent.
	siteForksVersion = 1
	// siteForksPackVersion is the version of the pack rule: a pack holds each commit that its entries list. A manifest of an older pack version gives no pack to reuse.
	siteForksPackVersion = 1
	// siteForkPackCap is the pack size over which a head is not written and its entry says tooLarge.
	siteForkPackCap = 32 << 20
)

// errForkPackTooLarge reports a pack over siteForkPackCap.
var errForkPackTooLarge = errors.New("pack over the cap")

// siteForkManifest is the area's listing: the entries of each open fork pull request and the bytes of the packs it names.
type siteForkManifest struct {
	Version     int             `json:"version"`
	PackVersion int             `json:"packVersion,omitempty"`
	Bytes       int64           `json:"bytes"`
	Items       []siteForkEntry `json:"items"`
}

// siteForkEntry is a shard entry plus the fork URL; the canonical alone carries the head with its pack, or pending, or tooLarge.
type siteForkEntry struct {
	siteMetaEntry
	Repo      protocol.RepoID `json:"repo"`
	Head      string          `json:"head,omitempty"`
	Pack      string          `json:"pack,omitempty"`
	PackBytes int64           `json:"packBytes,omitempty"`
	Pending   bool            `json:"pending,omitempty"`
	TooLarge  bool            `json:"tooLarge,omitempty"`
	Check     *siteMarkCheck  `json:"check,omitempty"`
}

// maintainSiteForks runs the fork pull request step: frozen under the lock, deleted with the key off, written with it on; a failure is one note, since the area never fails a push.
func maintainSiteForks(ws gitmsg.Workspace, client *objstore.Client, prefix string, refs map[string]string, cfg SiteCustomization, forks ForkPullSource, marks MarkSource, note func(string)) *ForkPullArea {
	on := cfg.ForkPullRequests == "true"
	keys, err := client.List(prefix + siteForksPrefix)
	if err != nil {
		note("fork pull requests: " + err.Error())
		return nil
	}
	if slices.Contains(keys, prefix+siteForksLockKey) {
		note("fork pull requests: locked by " + siteForksLockKey + ", nothing written")
		if !on {
			return nil
		}
		return readForkArea(client, prefix)
	}
	if !on {
		for _, key := range keys {
			if err := client.Delete(key); err != nil {
				note("fork pull requests: delete " + key + ": " + err.Error())
				return nil
			}
		}
		return nil
	}
	area, err := writeSiteForks(ws, client, prefix, refs, forks, notingMarks(marks, note))
	if err != nil {
		note("fork pull requests: " + err.Error())
		return nil
	}
	return area
}

// notingMarks wraps a source of facts so that its first failure in a pass gives one note, as the failed source of verified.json does.
func notingMarks(marks MarkSource, note func(string)) MarkSource {
	if marks == nil {
		return nil
	}
	noted := false
	return func(repo protocol.RepoID) (map[string]Mark, error) {
		facts, err := marks(repo)
		if err != nil && !noted {
			noted = true
			note("signature records: read the cache of " + string(repo) + ": " + err.Error())
		}
		return facts, err
	}
}

// readForkArea reports the area as its manifest lists it, nil when the manifest is absent or at another version.
func readForkArea(client *objstore.Client, prefix string) *ForkPullArea {
	var m siteForkManifest
	if found, err := objstore.ReadCompressedJSON(client, prefix+siteForksManifestKey, &m); err != nil || !found || m.Version != siteForksVersion {
		return nil
	}
	area := &ForkPullArea{Bytes: m.Bytes}
	for _, e := range m.Items {
		if e.Head != "" || e.Pending || e.TooLarge {
			area.Count++
		}
	}
	return area
}

// writeSiteForks writes the pack of each fetched head the manifest does not already name, then the manifest with the check of each entry, then sweeps the packs the manifest does not name.
func writeSiteForks(ws gitmsg.Workspace, client *objstore.Client, prefix string, refs map[string]string, forks ForkPullSource, marks MarkSource) (*ForkPullArea, error) {
	var pulls []ForkPull
	if forks != nil {
		var err error
		if pulls, err = forks(); err != nil {
			return nil, err
		}
	}
	sources := map[string]*objstore.LocalCommitSource{}
	defer func() {
		for _, src := range sources {
			src.Close()
		}
	}()
	manifest := siteForkManifest{Version: siteForksVersion, PackVersion: siteForksPackVersion, Items: []siteForkEntry{}}
	named := map[string]bool{}
	area := &ForkPullArea{}
	prior, priorChecks := priorForkPacks(client, prefix), priorForkChecks(client, prefix)
	facts := map[protocol.RepoID]map[string]Mark{}
	for _, pull := range pulls {
		src, ok := sources[pull.Dir]
		if !ok {
			src = objstore.NewLocalCommitSource(pull.Dir, "")
			sources[pull.Dir] = src
		}
		entries := forkPullEntries(src, pull)
		if len(entries) == 0 {
			continue
		}
		pull.Commits = make([]string, len(entries))
		for i, e := range entries {
			pull.Commits[i] = e.SHA
		}
		if err := checkForkEntries(ws, src, entries, priorChecks, forkFacts(facts, marks, pull.Repo)); err != nil {
			return nil, err
		}
		canonical := &entries[0]
		if pull.Head == "" {
			canonical.Pending = true
		} else {
			canonical.Head = pull.Head
			name, size := reuseForkPack(client, prefix, prior, forkPackKey(pull.Head, entries))
			var err error
			if name == "" {
				name, size, err = putForkPack(client, prefix, src, refs, pull)
			}
			switch {
			case errors.Is(err, errForkPackTooLarge):
				canonical.TooLarge = true
			case err != nil:
				return nil, err
			default:
				canonical.Pack, canonical.PackBytes = name, size
				if !named[name] {
					manifest.Bytes += size
				}
				named[name] = true
			}
		}
		manifest.Items = append(manifest.Items, entries...)
		area.Count++
	}
	data, err := objstore.CompressJSON(manifest, objstore.BrotliQualityFull)
	if err != nil {
		return nil, err
	}
	if err := objstore.PutCompressed(client, prefix+siteForksManifestKey, data, ""); err != nil {
		return nil, err
	}
	area.Bytes = manifest.Bytes
	return area, sweepForkPacks(client, prefix, named)
}

// priorForkPacks maps the head and the commits of each pull request the current manifest lists to its pack entry, so an unchanged pull request is not packed again; a manifest of an older pack version maps none.
func priorForkPacks(client *objstore.Client, prefix string) map[string]siteForkEntry {
	var m siteForkManifest
	found, err := objstore.ReadCompressedJSON(client, prefix+siteForksManifestKey, &m)
	out := map[string]siteForkEntry{}
	if err != nil || !found || m.Version != siteForksVersion || m.PackVersion != siteForksPackVersion {
		return out
	}
	// A canonical entry starts the entries of its pull request, and its edits follow it.
	for start := 0; start < len(m.Items); {
		end := start + 1
		for end < len(m.Items) && m.Items[end].Head == "" && !m.Items[end].Pending && !m.Items[end].TooLarge {
			end++
		}
		if canonical := m.Items[start]; canonical.Head != "" && canonical.Pack != "" {
			out[forkPackKey(canonical.Head, m.Items[start:end])] = canonical
		}
		start = end
	}
	return out
}

// priorForkChecks maps the full sha of each entry of the current manifest, of any pack version, to its check.
func priorForkChecks(client *objstore.Client, prefix string) map[string]siteMarkCheck {
	var m siteForkManifest
	found, err := objstore.ReadCompressedJSON(client, prefix+siteForksManifestKey, &m)
	out := map[string]siteMarkCheck{}
	if err != nil || !found || m.Version != siteForksVersion {
		return out
	}
	for _, e := range m.Items {
		if e.Check != nil {
			out[e.SHA] = *e.Check
		}
	}
	return out
}

// forkFacts returns the facts of a fork repository, read one time for each repository of a pass; a source that fails gives none, so each check before stays.
func forkFacts(memo map[protocol.RepoID]map[string]Mark, marks MarkSource, repo protocol.RepoID) map[string]Mark {
	if facts, ok := memo[repo]; ok || marks == nil {
		return facts
	}
	facts, err := marks(repo)
	if err != nil {
		log.Debug("fork pull request facts", "repo", repo, "error", err)
	}
	memo[repo] = facts
	return facts
}

// checkForkEntries sets the check of each entry by the record rule of verified.json against the manifest before; a fact with no email gives no check and deletes the check before.
func checkForkEntries(ws gitmsg.Workspace, src *objstore.LocalCommitSource, entries []siteForkEntry, prior map[string]siteMarkCheck, facts map[string]Mark) error {
	shas := make([]string, len(entries))
	records := map[string]siteMarkCheck{}
	for i, e := range entries {
		shas[i] = e.SHA
		if check, ok := prior[e.SHA]; ok {
			records[e.SHA] = check
		}
	}
	shared, err := sharedPrefixes(src, shas, facts)
	if err != nil {
		return err
	}
	named := maps.Clone(facts)
	maps.DeleteFunc(named, func(_ string, fact Mark) bool { return fact.Email == "" && !fact.Denied })
	for sha := range records {
		if fact, ok := facts[sha[:min(12, len(sha))]]; ok && fact.Email == "" && !fact.Denied {
			delete(records, sha)
		}
	}
	next := mergeMarkRecords(records, named, shas, shared, false, ws.Email, ws.Today)
	for i := range entries {
		if check, ok := next[entries[i].SHA]; ok {
			entries[i].Check = &check
		}
	}
	return nil
}

// forkPackKey names the pack of a pull request by its head and the sorted shas of its commits, so a new edit builds a new pack.
func forkPackKey(head string, entries []siteForkEntry) string {
	shas := make([]string, len(entries))
	for i, e := range entries {
		shas[i] = e.SHA
	}
	slices.Sort(shas)
	return head + " " + strings.Join(shas, " ")
}

// reuseForkPack returns the prior pack of a pull request when its head and commits are the same and the bucket still has it, else "".
func reuseForkPack(client *objstore.Client, prefix string, prior map[string]siteForkEntry, key string) (string, int64) {
	e, ok := prior[key]
	if !ok || !bucketHasForkPack(client, prefix, e.Pack) {
		return "", 0
	}
	return e.Pack, e.PackBytes
}

// bucketHasForkPack reports whether the area holds the named pack.
func bucketHasForkPack(client *objstore.Client, prefix, name string) bool {
	_, _, err := client.HeadObject(prefix + siteForksPackPrefix + name + ".pack")
	return err == nil
}

// forkPullEntries reads the review commits of one pull request from the fork repository under their full shas; a canonical it cannot read drops the pull request.
func forkPullEntries(src *objstore.LocalCommitSource, pull ForkPull) []siteForkEntry {
	entries := make([]siteForkEntry, 0, len(pull.Commits))
	for _, name := range pull.Commits {
		sha, objType, ok := src.Resolve(name)
		body, found := src.Commit(sha)
		if !ok || objType != "commit" || !found {
			if len(entries) == 0 {
				return nil
			}
			continue
		}
		c, err := parseBucketCommit(sha, body)
		if err != nil {
			continue
		}
		entries = append(entries, siteForkEntry{siteMetaEntry: metaOf(c.item), Repo: pull.Repo})
	}
	return entries
}

// gitError adds the first stderr line of a failed git command to err, which names what git refused.
func gitError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
		return fmt.Errorf("%w: %s", err, line)
	}
	return err
}

// putForkPack builds the pack of one head and uploads it unless the bucket has it; it returns the pack name and size.
func putForkPack(client *objstore.Client, prefix string, src *objstore.LocalCommitSource, refs map[string]string, pull ForkPull) (string, int64, error) {
	name, pack, idx, err := buildForkPack(src, refs, pull)
	if err != nil {
		return "", 0, err
	}
	if len(pack) > siteForkPackCap {
		return "", 0, errForkPackTooLarge
	}
	packKey := prefix + siteForksPackPrefix + name + ".pack"
	if bucketHasForkPack(client, prefix, name) {
		return name, int64(len(pack)), nil
	}
	// The index goes first, so a pack the bucket has is a pack it can read.
	for _, part := range []struct {
		key  string
		data []byte
	}{{prefix + siteForksPackPrefix + name + ".idx", idx}, {packKey, pack}} {
		headers := map[string]string{"Content-Type": "application/octet-stream", "Cache-Control": siteCacheControl(part.key)}
		if err := client.PutWithHeaders(part.key, part.data, headers); err != nil {
			return "", 0, fmt.Errorf("upload %s: %w", part.key, err)
		}
	}
	return name, int64(len(pack)), nil
}

// buildForkPack packs the objects reachable from the head and from no bucket tip, plus the review commits, with offset deltas inside the pack only.
func buildForkPack(src *objstore.LocalCommitSource, refs map[string]string, pull ForkPull) (name string, pack, idx []byte, err error) {
	args := []string{"rev-list", "--objects", pull.Head, "--not"}
	tips, _ := localTips(src, refs)
	out, err := siteGitCommand(src, append(args, tips...)...).Output()
	if err != nil {
		return "", nil, nil, fmt.Errorf("rev-list %s: %w", pull.Head, gitError(err))
	}
	objects := strings.TrimSpace(string(out)) + "\n" + strings.Join(pull.Commits, "\n") + "\n"
	dir, err := os.MkdirTemp("", "gitsocial-fork-pack-")
	if err != nil {
		return "", nil, nil, fmt.Errorf("pack temp dir: %w", err)
	}
	defer os.RemoveAll(dir)
	cmd := siteGitCommand(src, "-c", "pack.indexVersion=2", "-c", "pack.packSizeLimit=0", "pack-objects", "-q", "--delta-base-offset", filepath.Join(dir, "pack"))
	cmd.Stdin = strings.NewReader(objects)
	if _, err := cmd.Output(); err != nil {
		return "", nil, nil, fmt.Errorf("pack-objects %s: %w", pull.Head, gitError(err))
	}
	written, err := filepath.Glob(filepath.Join(dir, "pack-*.pack"))
	if err != nil || len(written) != 1 {
		return "", nil, nil, fmt.Errorf("pack-objects %s: %d packfiles written, want one", pull.Head, len(written))
	}
	name = strings.TrimSuffix(filepath.Base(written[0]), ".pack")
	if pack, err = os.ReadFile(written[0]); err != nil {
		return "", nil, nil, fmt.Errorf("read packfile: %w", err)
	}
	if idx, err = os.ReadFile(filepath.Join(dir, name+".idx")); err != nil {
		return "", nil, nil, fmt.Errorf("read pack index: %w", err)
	}
	return name, pack, idx, nil
}

// localTips returns the bucket ref tips the local repository can read, so a tip another clone pushed does not fail the pack; all is true when it can read each tip.
func localTips(src *objstore.LocalCommitSource, refs map[string]string) (tips []string, all bool) {
	all = true
	for _, sha := range refs {
		if _, _, ok := src.Resolve(sha); ok && len(sha) == 40 {
			tips = append(tips, sha)
		} else {
			all = false
		}
	}
	return tips, all
}

// sweepForkPacks deletes every pack under the area that the manifest just written does not name.
func sweepForkPacks(client *objstore.Client, prefix string, named map[string]bool) error {
	keys, err := client.List(prefix + siteForksPackPrefix)
	if err != nil {
		return fmt.Errorf("list fork packs: %w", err)
	}
	for _, key := range keys {
		base := key[strings.LastIndex(key, "/")+1:]
		name := strings.TrimSuffix(strings.TrimSuffix(base, ".pack"), ".idx")
		if named[name] {
			continue
		}
		if err := client.Delete(key); err != nil {
			return fmt.Errorf("delete %s: %w", key, err)
		}
	}
	return nil
}
