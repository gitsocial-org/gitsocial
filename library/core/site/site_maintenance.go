// site_maintenance.go - the site's share of the post-push pass, run as the remote helper's hook

package site

import (
	"fmt"
	"os"

	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// PostPushMaintenance maintains the site after a push: the shell, the config and tags artifacts, the item indexes, the fork pull request area, the front page and the skip marker.
func PostPushMaintenance(out objstore.PushOutcome, forks ForkPullSource) {
	client, prefix := out.Client, out.Prefix
	// A thin bucket publishes no site, since the site reads a history it does not carry.
	if out.Thin {
		if enabled, _, probeErr := siteEnabled(client, prefix); probeErr == nil && enabled {
			fmt.Fprintf(os.Stderr, "gitsocial s3: thin fork bucket; its existing site is no longer maintained (detach with `gitsocial push --full`)\n")
		}
		return
	}
	// One local commit source serves the pass; the helper runs as a git child, so the pushed objects are already here.
	src := objstore.NewLocalCommitSource(out.GitDir, "")
	defer src.Close()
	// The pushed site.publish guard is the only enabler, so a plain s3:// remote stays clean.
	out.Progress.Call("maintenance: site artifacts", 0, 0)
	// The site step of a gitsocial push names the cause in its end line, so the hook only logs it.
	cfg, _, err := readSiteCustomization(client, prefix, out.Refs, out.Override, src)
	if err != nil {
		log.Warn("read site config", "error", err)
		return
	}
	if cfg.Publish != "true" {
		if enabled, _, probeErr := siteEnabled(client, prefix); probeErr == nil && enabled {
			fmt.Fprintf(os.Stderr, "gitsocial s3: bucket has a site; set `gitsocial config site set publish true` to keep maintaining it\n")
		}
		return
	}
	// The refs-derived artifacts depend only on the refs listing and HEAD, so the marker can skip them. The items append below is not gated on it.
	shellVersion, verErr := siteVersion()
	upToDate, digest := false, ""
	if verErr == nil {
		upToDate, digest = siteMaintenanceUpToDate(client, prefix, shellVersion, out.Override)
	}
	shellUploaded := false
	if !upToDate {
		// Shell first, so no reader sees data artifacts without an entry page.
		var err error
		if shellUploaded, err = ensureSiteShell(client, prefix); err != nil {
			fmt.Fprintf(os.Stderr, "gitsocial s3: site refresh: %v\n", err)
		}
		if err := writeSitePMConfig(client, prefix, out.Refs, src); err != nil {
			fmt.Fprintf(os.Stderr, "gitsocial s3: site pm config: %v\n", err)
		}
		if err := writeSiteCustomization(client, prefix, out.Refs, out.Override, src); err != nil {
			fmt.Fprintf(os.Stderr, "gitsocial s3: site customization: %v\n", err)
		}
		if err := writeSiteTags(client, prefix, out.Refs, src); err != nil {
			fmt.Fprintf(os.Stderr, "gitsocial s3: site tags: %v\n", err)
		}
	}
	codeRead := updatePushedSiteItems(out, src)
	out.Progress.Call("maintenance: fork pull requests", 0, 0)
	maintainSiteForks(client, prefix, out.Refs, cfg, forks, func(msg string) { fmt.Fprintf(os.Stderr, "gitsocial s3: %s\n", msg) })
	// A shell upload overwrites the dual-owned index.html, so reclaim the front page in the one case the marker below would still be stamped.
	reclaimOK := true
	if shellUploaded {
		reclaimOK = reclaimSitePagesFront(client, prefix, out.Refs, out.Override, src)
	}
	// Stamp the marker only when this pass left nothing a later site pass must still do; a withheld marker costs one extra pass, a wrong one costs a skip.
	if !upToDate && reclaimOK && codeRead && out.ManifestOK {
		pagesState, pagesPending := sitePagesState(client, prefix, out.Refs, out.Override, src)
		if !siteItemsBootstrapPending(client, prefix, out.Refs) && !pagesPending {
			writeSitePushState(client, prefix, shellVersion, digest, pagesState)
		}
	}
}

// updatePushedSiteItems brings the artifacts of each data branch to its bucket ref, so the deferred transfers of one gitsocial push are covered, plus the code index; false means the code index waits for an unreadable bucket HEAD.
func updatePushedSiteItems(out objstore.PushOutcome, src *objstore.LocalCommitSource) bool {
	client, prefix := out.Client, out.Prefix
	for _, ext := range siteItemsExts {
		dst := "refs/heads/gitmsg/" + ext
		tip, present := out.Refs[dst]
		sha, updated := out.Updates[dst]
		var err error
		switch {
		case present:
			err = updateSiteItemsIndex(client, prefix, ext, tip, &siteProgress{progress: out.Progress, ext: ext, src: src})
		case updated && sha == "":
			err = deleteSiteArtifacts(client, prefix, ext)
		default:
			continue
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "gitsocial s3: items index %s: %v\n", ext, err)
		}
	}
	// The default branch is the HEAD of the bucket, as in a rebuild; the checkout of the pusher has no effect on the code index.
	defaultBranch, err := readSiteDefaultBranch(client, prefix)
	if err != nil {
		// A guessed default branch moves the corpus tip, so the index waits for the next pass.
		fmt.Fprintf(os.Stderr, "gitsocial s3: code index: %v; the next pass updates it\n", err)
		return false
	}
	sp := &siteProgress{progress: out.Progress, ext: siteCodeExt, src: src}
	if err := updateSiteCodeIndex(client, prefix, codeBranchTips(out.Refs, defaultBranch), defaultBranch, sp); err != nil {
		fmt.Fprintf(os.Stderr, "gitsocial s3: code index: %v\n", err)
	}
	return true
}

// reclaimSitePagesFront re-writes index.html after a shell upload clobbered it, but only when the page set is complete and current; ok=false only on a failed reclaim.
func reclaimSitePagesFront(client *objstore.Client, prefix string, refs map[string]string, ov objstore.SiteOverride, src *objstore.LocalCommitSource) (ok bool) {
	cfg, cfgOK, err := readSiteCustomization(client, prefix, refs, ov, src)
	if err != nil {
		return false // can't tell if a reclaim was needed: withhold the marker
	}
	url, on := sitePagesEffective(cfg, cfgOK)
	if !on {
		return true // layer off: index.html is legitimately the shell
	}
	site, err := sitePageSiteWithAvatars(client, prefix, cfg, url)
	if err != nil {
		return false
	}
	manifest, err := readSitePagesManifest(client, prefix)
	if err != nil {
		return false
	}
	if manifest == nil || manifest.Cursor != nil || manifest.SiteHash != sitePageSiteHash(site) {
		return true // page set pending/stale: a site rebuild redoes it and reclaims
	}
	_, tips, err := readSitePagesManifests(client, prefix, refs)
	if err != nil {
		return false
	}
	if !sitePagesTipsCurrent(manifest, tips) {
		return true // tips moved: pending, a site rebuild redoes it and reclaims
	}
	// A failed read of HEAD gives the front page no default branch, as before.
	defaultBranch, _ := readSiteDefaultBranch(client, prefix)
	home := readSiteFrontHome(src, site, refs, defaultBranch, siteFileDocsFromState(manifest.Files))
	if err := writeSiteFrontPage(client, prefix, site, home); err != nil {
		fmt.Fprintf(os.Stderr, "gitsocial s3: reclaim front page: %v\n", err)
		return false
	}
	return true
}
