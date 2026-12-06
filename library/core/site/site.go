// site.go - the embedded static read-surface shell for bucket-hosted repos

package site

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// siteFiles holds the browser-only read surface uploaded alongside a bucket-hosted repo.
//
//go:embed assets
var siteFiles embed.FS

// Site state keys under the dot-prefixed namespace no git ref can collide with.
const (
	// siteVersionKey records the hash of the shipped site files, so a push can skip a current bucket.
	siteVersionKey = ".gitsocial/site/version"
	// siteStatsKey holds push-computed counts the analytics page reads.
	siteStatsKey = ".gitsocial/site/stats.json"
	// siteShellPrefix roots the versioned, immutable shell directories.
	siteShellPrefix = ".gitsocial/site/shell/"
	// siteShellPrevKey records the outgoing shell revision across a version change, so an interrupted sweep retries on later passes.
	siteShellPrevKey = ".gitsocial/site/shellprev"
	// siteWorkerKey holds the service worker outside the shell, so a site keeps one registration across shell versions.
	siteWorkerKey = ".gitsocial/site/gs-sw.js"
	// siteWorkerName is the embedded name of the service worker.
	siteWorkerName = "gs-sw.js"
)

// shellDirFor returns the versioned shell directory a site version's assets live under.
func shellDirFor(version string) string {
	if len(version) > 12 {
		version = version[:12]
	}
	return siteShellPrefix + version + "/"
}

// siteFileNames lists the embedded site files in upload order, relative to site/, walking subdirectories.
func siteFileNames() ([]string, error) {
	var names []string
	err := fs.WalkDir(siteFiles, "assets", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			names = append(names, strings.TrimPrefix(path, "assets/"))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read embedded assets dir: %w", err)
	}
	sort.Strings(names)
	return names, nil
}

// siteContentType maps a site file to the Content-Type it must be served with.
func siteContentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".json"):
		return "application/json"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".woff2"):
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}

// siteCompressible reports whether a site file is a text asset worth brotli-compressing; a bucket does not compress on the fly.
func siteCompressible(name string) bool {
	return strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".html") ||
		strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".css")
}

// siteVersion hashes the names and raw bytes of every embedded site file, so a change in compression settings cannot read as a change in content.
func siteVersion() (string, error) {
	names, err := siteFileNames()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, name := range names {
		data, err := siteFiles.ReadFile("assets/" + name)
		if err != nil {
			return "", fmt.Errorf("read embedded %s: %w", name, err)
		}
		fmt.Fprintf(h, "%s %d\n", name, len(data))
		h.Write(data)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// putSiteAsset puts one browser-facing site asset, brotli-storing the text ones. A bucket does not negotiate, so only assets no other client fetches belong here.
func putSiteAsset(client *objstore.Client, key, name string, data []byte) error {
	headers := map[string]string{"Content-Type": siteContentType(name)}
	// Assets ship once per shell version, so pay full-quality brotli once.
	if siteCompressible(name) {
		compressed, err := objstore.BrotliCompress(data, objstore.BrotliQualityShard)
		if err != nil {
			return fmt.Errorf("compress %s: %w", name, err)
		}
		data = compressed
		headers["Content-Encoding"] = "br"
	}
	if err := client.PutWithHeaders(key, data, headers); err != nil {
		return fmt.Errorf("upload %s: %w", key, err)
	}
	return nil
}

// uploadSiteFile puts one embedded site file at a key.
func uploadSiteFile(client *objstore.Client, key, name string) error {
	data, err := siteFiles.ReadFile("assets/" + name)
	if err != nil {
		return fmt.Errorf("read embedded %s: %w", name, err)
	}
	return putSiteAsset(client, key, name, data)
}

// siteIndexHTML returns the embedded index.html with its asset references
// pointed into the versioned shell directory and the directory announced to
// the scripts. Every substitution must land, or the embedded source drifted.
func siteIndexHTML(shellDir string) ([]byte, error) {
	data, err := siteFiles.ReadFile("assets/index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded index.html: %w", err)
	}
	html := string(data)
	subs := [][2]string{
		{`<link rel="stylesheet" href="pages-core.css">`, `<link rel="stylesheet" href="` + shellDir + `pages-core.css">`},
		{`<link rel="stylesheet" href="pages-full.css">`, `<link rel="stylesheet" href="` + shellDir + `pages-full.css">`},
		{`<script src="icons.js">`, `<script>window.GS_SHELL="` + shellDir + `";</script>` + "\n" + `<script src="` + shellDir + `icons.js">`},
		{`<script src="gs-resolve.js">`, `<script src="` + shellDir + `gs-resolve.js">`},
		{`<script src="gs-core.js">`, `<script src="` + shellDir + `gs-core.js">`},
		{`<script src="gs-render.js">`, `<script src="` + shellDir + `gs-render.js">`},
		{`<script src="gs-app.js">`, `<script src="` + shellDir + `gs-app.js">`},
	}
	for _, s := range subs {
		if strings.Count(html, s[0]) != 1 {
			return nil, fmt.Errorf("index.html reference %q found %d times, want one", s[0], strings.Count(html, s[0]))
		}
		html = strings.Replace(html, s[0], s[1], 1)
	}
	return []byte(html), nil
}

// uploadShellIndexHTML puts the shell index.html with versioned references, the flip on every shell upload and on the pages-disable path.
func uploadShellIndexHTML(client *objstore.Client, prefix string) error {
	version, err := siteVersion()
	if err != nil {
		return err
	}
	html, err := siteIndexHTML(shellDirFor(version))
	if err != nil {
		return err
	}
	return putSiteAsset(client, prefix+"index.html", "index.html", html)
}

// uploadSiteFiles puts every embedded site file into the versioned shell
// directory, flips index.html to reference it, writes the version marker and
// sweeps the revision before the previous one. The order is the guarantee: a
// reader never sees a reference before its target exists.
func uploadSiteFiles(client *objstore.Client, prefix string) error {
	names, err := siteFileNames()
	if err != nil {
		return err
	}
	version, err := siteVersion()
	if err != nil {
		return err
	}
	shellDir := shellDirFor(version)
	previous, _ := client.Get(prefix + siteVersionKey)
	// The shell is dozens of small files, each a round trip, so they upload through the pool.
	if err := objstore.FirstError(objstore.RunParallel(len(names), func(i int) error {
		switch names[i] {
		case "index.html":
			return nil // the flip below, after every target exists
		case siteWorkerName:
			return uploadSiteFile(client, prefix+siteWorkerKey, names[i])
		}
		return uploadSiteFile(client, prefix+shellDir+names[i], names[i])
	})); err != nil {
		return err
	}
	if err := uploadShellIndexHTML(client, prefix); err != nil {
		return err
	}
	// Sweep the retired grammar bundle so a bucket pushed by an earlier binary stays tidy.
	_ = client.Delete(prefix + obsoletePrismExtraKey)
	// The outgoing revision is recorded before the marker moves, so a crash
	// between the two leaves a retriable state, never an uncollectable one.
	if prev := strings.TrimSpace(string(previous)); prev != "" && prev != version {
		if err := client.Put(prefix+siteShellPrevKey, []byte(shellDirFor(prev)+"\n")); err != nil {
			return fmt.Errorf("write shell prev marker: %w", err)
		}
	}
	if err := client.Put(prefix+siteVersionKey, []byte(version+"\n")); err != nil {
		return fmt.Errorf("write site version: %w", err)
	}
	sweepShellRevisions(client, prefix, names, shellDir)
	return nil
}

// sweepShellRevisions removes shell directories outside the kept pair, and the
// root-level copies once the previous revision is itself a shell directory:
// pages a pre-versioning binary generated reference the root names until the
// budgeted regeneration finishes, so the first transition keeps them as grace.
// It runs on every shell upload from the durable prev marker, so a failed or
// interrupted sweep retries on the next pass instead of leaving orphans.
func sweepShellRevisions(client *objstore.Client, prefix string, names []string, keepCurrent string) {
	prev, err := client.Get(prefix + siteShellPrevKey)
	if err != nil && !errors.Is(err, objstore.ErrNotFound) {
		return // transient: the next pass retries
	}
	keepPrevious := strings.TrimSpace(string(prev))
	keys, err := client.List(prefix + siteShellPrefix)
	if err != nil {
		return
	}
	previousExists := false
	for _, key := range keys {
		rel := strings.TrimPrefix(key, prefix)
		rev, _, ok := strings.Cut(strings.TrimPrefix(rel, siteShellPrefix), "/")
		if !ok {
			continue
		}
		if dir := siteShellPrefix + rev + "/"; dir == keepPrevious {
			previousExists = true
		} else if dir != keepCurrent {
			_ = client.Delete(key)
		}
	}
	if keepPrevious == "" || !previousExists {
		return
	}
	// One probe gates the root sweep, so a clean bucket costs a HEAD, not deletes.
	if _, _, err := client.HeadObject(prefix + "gs-app.js"); err != nil {
		return
	}
	// The root-level copies an earlier binary served; index.html stays, it is the flip itself.
	for _, name := range names {
		if name != "index.html" {
			_ = client.Delete(prefix + name)
		}
	}
}

// obsoletePrismExtraKey is the retired extra-grammars bundle, swept on every shell upload.
const obsoletePrismExtraKey = ".gitsocial/site/prism-extra.js"

// siteEnabled reports whether the bucket carries the static read surface, by its version marker, or by index.html when that marker is absent.
func siteEnabled(client *objstore.Client, prefix string) (enabled bool, markerVersion string, err error) {
	current, err := client.Get(prefix + siteVersionKey)
	switch {
	case err == nil:
		return true, strings.TrimSpace(string(current)), nil
	case errors.Is(err, objstore.ErrNotFound):
		_, _, headErr := client.HeadObject(prefix + "index.html")
		if errors.Is(headErr, objstore.ErrNotFound) {
			return false, "", nil
		}
		if headErr != nil {
			return false, "", fmt.Errorf("probe site shell: %w", headErr)
		}
		return true, "", nil
	default:
		return false, "", fmt.Errorf("read site version: %w", err)
	}
}

// ensureSiteShell uploads the embedded site files when the bucket's version marker differs from this binary's; uploaded=true lets a caller reclaim index.html.
func ensureSiteShell(client *objstore.Client, prefix string) (uploaded bool, err error) {
	version, err := siteVersion()
	if err != nil {
		return false, err
	}
	current, err := client.Get(prefix + siteVersionKey)
	if err == nil && strings.TrimSpace(string(current)) == version {
		return false, nil
	}
	if err != nil && !errors.Is(err, objstore.ErrNotFound) {
		return false, fmt.Errorf("read site version: %w", err)
	}
	return true, uploadSiteFiles(client, prefix)
}

// readSiteDefaultBranch returns the repo's default branch name from the bucket's HEAD symref; empty when HEAD is absent or not a symref, and an error when the read fails.
func readSiteDefaultBranch(client *objstore.Client, prefix string) (string, error) {
	body, err := client.Get(prefix + "HEAD")
	if errors.Is(err, objstore.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the bucket HEAD: %w", err)
	}
	target := strings.TrimSpace(string(body))
	ref, ok := strings.CutPrefix(target, "ref:")
	if !ok {
		return "", nil
	}
	return strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/"), nil
}

// writeSiteHead points the bucket HEAD at the default branch of the workspace when the bucket has that branch and its HEAD names another one.
func writeSiteHead(client *objstore.Client, prefix string, refs map[string]string, branch string) error {
	if branch == "" || refs["refs/heads/"+branch] == "" {
		return nil
	}
	if current, err := readSiteDefaultBranch(client, prefix); err == nil && current == branch {
		return nil
	}
	body := []byte("ref: refs/heads/" + branch + "\n")
	if err := client.PutWithHeaders(prefix+"HEAD", body, map[string]string{"Content-Type": "text/plain"}); err != nil {
		return fmt.Errorf("write HEAD: %w", err)
	}
	return nil
}

// WriteSiteStats publishes the small stats blob the browser reads in one fetch, refreshed on `gitsocial push --site-only`.
func WriteSiteStats(remoteURL string, env objstore.HelperEnv, stats map[string]any) error {
	client, prefix, err := objstore.ClientForRemote(remoteURL, env)
	if err != nil {
		return err
	}
	data, err := json.Marshal(stats)
	if err != nil {
		return fmt.Errorf("marshal site stats: %w", err)
	}
	// Brotli-compressed like the item corpora; the commit times can be large.
	comp, err := objstore.BrotliCompress(data, objstore.BrotliQualityFull)
	if err != nil {
		return fmt.Errorf("compress site stats: %w", err)
	}
	if err := client.PutWithHeaders(prefix+siteStatsKey, comp, map[string]string{"Content-Type": "application/json", "Content-Encoding": "br"}); err != nil {
		return fmt.Errorf("upload %s: %w", siteStatsKey, err)
	}
	return nil
}

// Rebuild syncs the avatar store, uploads the shell, seeds the refs manifest, runs the item-artifact state machine over every data branch and maintains the fork pull request area. It sends no refs, and the site.publish of the config that the bucket holds, with the override, is the only enabler.
func Rebuild(ws gitmsg.Workspace, remoteURL string, env objstore.HelperEnv, cacheDir string, ov objstore.SiteOverride, progress objstore.Progress, forks ForkPullSource) (published, complete bool, area *ForkPullArea, err error) {
	client, prefix, err := objstore.ClientForRemote(remoteURL, env)
	if err != nil {
		return false, false, nil, err
	}
	// The thin marker is read from the bucket, not per-clone config, so the refusal holds from any clone.
	if upstream, thinErr := objstore.ThinUpstreamURL(client, prefix); thinErr == nil && upstream != "" {
		return false, false, nil, fmt.Errorf("upstream %s: %w", upstream, objstore.ErrThinBucket)
	}
	src := objstore.NewLocalCommitSource(env.GitDir, ws.Dir)
	defer src.Close()
	// The pass reads the config that the bucket holds, as the hook does; the listing writes nothing, so a bucket with no publish stays clean.
	refs, err := objstore.ReadRemoteRefs(client, prefix)
	if err != nil {
		return false, false, nil, fmt.Errorf("read the refs of the bucket: %w", err)
	}
	eff, _, err := readSiteCustomization(client, prefix, refs, ov, src)
	if err != nil {
		return false, false, nil, err
	}
	if eff.Publish != "true" {
		if enabled, _, probeErr := siteEnabled(client, prefix); probeErr == nil && enabled {
			progress.Call("bucket has a site; set `gitsocial config site set publish true` to keep maintaining it", 1, 1)
		}
		return false, false, nil, nil
	}
	// A site key that is set and not pushed has no effect, so the step names the push that sends it.
	if local, readErr := git.ReadRef(ws.Dir, "refs/gitmsg/core/config"); readErr == nil && local != "" && !strings.HasPrefix(refs["refs/gitmsg/core/config"], local) {
		progress.Call("the site config of the workspace is not in the bucket: run gitsocial push", 0, 0)
	}
	// HEAD goes before the marker check, so the skip digest and the code index of this pass read the default branch of the workspace.
	if branch, branchErr := git.GetDefaultBranch(ws.Dir); branchErr == nil {
		if err := writeSiteHead(client, prefix, refs, branch); err != nil {
			progress.Call("site HEAD: "+err.Error(), 0, 0)
		}
	}
	if complete, err = rebuildSite(client, prefix, src, ov, progress, workspaceAvatarStore(ws, cacheDir)); err != nil {
		return true, complete, nil, err
	}
	// The area follows the fork heads, which no bucket ref names, so the skip marker does not gate it.
	note := func(msg string) { progress.Call(msg, 0, 0) }
	return true, complete, maintainSiteForks(client, prefix, refs, eff, forks, note), nil
}

// rebuildSite is Rebuild over a resolved client, prefix and avatar store; complete is false when a bootstrap still owes work a later pass must finish.
func rebuildSite(client *objstore.Client, prefix string, src *objstore.LocalCommitSource, ov objstore.SiteOverride, progress objstore.Progress, avatarStore string) (complete bool, err error) {
	// A new manifest moves the skip digest, so the sync runs before the marker check.
	if err := syncAvatarStore(client, prefix, avatarStore, progress); err != nil {
		return false, fmt.Errorf("avatar store: %w", err)
	}
	// Skip the pass when nothing a site artifact derives from has moved since the last one at this shell version.
	shellVersion, err := siteVersion()
	if err != nil {
		return false, err
	}
	upToDate, skipDigest := siteMaintenanceUpToDate(client, prefix, shellVersion, ov)
	if upToDate {
		progress.Call("site up to date", 1, 1)
		return true, nil
	}
	if err := uploadSiteFiles(client, prefix); err != nil {
		return false, err
	}
	// The manifest is the site's listing of the bucket, and publishing it heals one an interrupted push left behind.
	refs, err := objstore.RebuildRefManifest(client, prefix, progress)
	if err != nil {
		return false, fmt.Errorf("site manifest: %w", err)
	}
	// Keep the dumb-HTTP surface in step, so a site-only push also heals a stale listing.
	objstore.LogDumbTransportInfo(client, prefix, src, refs, false)
	if err := writeSitePMConfig(client, prefix, refs, src); err != nil {
		return false, err
	}
	if err := writeSiteCustomization(client, prefix, refs, ov, src); err != nil {
		return false, err
	}
	if err := writeSiteTags(client, prefix, refs, src); err != nil {
		return false, err
	}
	// A failed read of HEAD gives no default branch here, as before; only the hook skips the code index for it.
	defaultBranch, _ := readSiteDefaultBranch(client, prefix)
	if err := rebuildSiteItems(client, prefix, refs, defaultBranch, src, progress); err != nil {
		return false, err
	}
	// The page layer projects the item artifacts, and only a complete index: pages from a partial one would claim a wrong prefix.
	itemsPending := siteItemsBootstrapPending(client, prefix, refs)
	pagesPending, pagesState := itemsPending, ""
	if !itemsPending {
		var err error
		if pagesPending, pagesState, err = rebuildSitePages(client, prefix, refs, defaultBranch, src, progress, ov); err != nil {
			return false, err
		}
	} else if cfg, ok, err := readSiteCustomization(client, prefix, refs, ov, src); err == nil {
		if _, on := sitePagesEffective(cfg, ok); on {
			progress.Call("site pages: deferred (items index bootstrap in progress; push again or run `gitsocial push --site-only`)", 1, 1)
		}
	}
	// Stamp the marker only after a pass that finished; a bootstrap still in progress has work no ref move signals.
	if !itemsPending && !pagesPending {
		writeSitePushState(client, prefix, shellVersion, skipDigest, pagesState)
	}
	return !itemsPending && !pagesPending, nil
}
