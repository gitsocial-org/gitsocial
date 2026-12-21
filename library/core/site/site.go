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
	"strconv"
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
// interrupted sweep retries at the next shell version or push --site-only.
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

// ensureSiteShell uploads the embedded site files when the bucket's version marker differs from this binary's.
func ensureSiteShell(client *objstore.Client, prefix string) error {
	version, err := siteVersion()
	if err != nil {
		return err
	}
	current, err := client.Get(prefix + siteVersionKey)
	if err == nil && strings.TrimSpace(string(current)) == version {
		return nil
	}
	if err != nil && !errors.Is(err, objstore.ErrNotFound) {
		return fmt.Errorf("read site version: %w", err)
	}
	return uploadSiteFiles(client, prefix)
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

// writeSiteStats publishes the commit times of the default branch of the bucket from the local object database, which the analytics page reads in one fetch; no default branch in the bucket writes nothing.
func writeSiteStats(client *objstore.Client, prefix string, refs map[string]string, branch string, src *objstore.LocalCommitSource) error {
	tip := refs["refs/heads/"+branch]
	if branch == "" || tip == "" || src == nil {
		return nil
	}
	out, err := siteGitCommand(src, "log", "--format=%ct", tip).Output()
	if err != nil {
		return fmt.Errorf("read the commit times of %s: %w", branch, err)
	}
	fields := strings.Fields(string(out))
	times := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, err := strconv.Atoi(f); err == nil {
			times = append(times, n)
		}
	}
	data, err := json.Marshal(map[string]any{"branch": branch, "commits": len(times), "commitTimes": times})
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

// Rebuild runs the site pass of the site step of a push, which sends no refs, over the refs of the bucket; the site.publish of the config that the bucket holds, with the override, is the only enabler; repairShell uploads the shell at the same version.
func Rebuild(ws gitmsg.Workspace, remoteURL string, env objstore.HelperEnv, cacheDir string, ov objstore.SiteOverride, progress objstore.Progress, forks ForkPullSource, marks MarkSource, repairShell bool) (published, complete bool, area *ForkPullArea, err error) {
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
	// The listing writes nothing, so a bucket with no publish stays clean.
	refs, err := objstore.ReadRemoteRefs(client, prefix)
	if err != nil {
		return false, false, nil, fmt.Errorf("read the refs of the bucket: %w", err)
	}
	in, err := readPassInputs(client, prefix, refs, ov, src)
	if err != nil {
		return false, false, nil, err
	}
	// A site key that is set and not pushed has no effect, so the step names the push that sends it.
	if local, readErr := git.ReadRef(ws.Dir, "refs/gitmsg/core/config"); in.cfg.Publish == "true" && readErr == nil && local != "" && !strings.HasPrefix(refs["refs/gitmsg/core/config"], local) {
		progress.Call("the site config of the workspace is not in the bucket: run gitsocial push", 0, 0)
	}
	if branch, branchErr := git.DefaultBranch(ws.Dir); branchErr == nil {
		in.head = branch
	}
	in.avatarStore = workspaceAvatarStore(ws, cacheDir)
	in.progress, in.note, in.forks, in.repairShell = progress, progress, forks, repairShell
	in.marks, in.ws = marks, ws
	return sitePass(in)
}
