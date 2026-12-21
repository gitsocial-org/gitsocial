// site_maintenance.go - the one site pass, and its entry in the hook of the remote helper

package site

import (
	"fmt"
	"os"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// passInputs is what one site pass reads: the bucket, its refs, the config of the bucket with the override, and what only its entry knows.
type passInputs struct {
	client      *objstore.Client
	prefix      string
	refs        map[string]string
	cfg         SiteCustomization
	cfgOK       bool
	ov          objstore.SiteOverride
	src         *objstore.LocalCommitSource
	head        string // the branch that the pass writes as the bucket HEAD, "" for no write
	avatarStore string
	progress    objstore.Progress
	note        objstore.Progress // the lines of the pass for the user, in the form of its entry
	forks       ForkPullSource
	marks       MarkSource
	ws          gitmsg.Workspace // the repository of the facts of the marks step, the email of the pusher and the day of a new record
	repairShell bool             // push --site-only runs all the steps of the pass and uploads each shell file and sweeps, also at the same shell version
}

// readPassInputs reads the config of a pass from the config ref of the bucket with the override, the one read of it that each entry makes.
func readPassInputs(client *objstore.Client, prefix string, refs map[string]string, ov objstore.SiteOverride, src *objstore.LocalCommitSource) (passInputs, error) {
	cfg, ok, err := readSiteCustomization(client, prefix, refs, ov, src)
	if err != nil {
		return passInputs{}, err
	}
	return passInputs{client: client, prefix: prefix, refs: refs, cfg: cfg, cfgOK: ok, ov: ov, src: src}, nil
}

// sitePass runs the one sequence of a site pass: guard, HEAD, avatars, marks, marker check, shell, artifacts, items, stats, pages, marker, fork area; complete is false while a bootstrap has work left.
func sitePass(in passInputs) (published, complete bool, area *ForkPullArea, err error) {
	client, prefix, refs := in.client, in.prefix, in.refs
	// The publish of the bucket config is the only enabler, so a plain s3:// remote stays clean.
	if in.cfg.Publish != "true" {
		if enabled, _, probeErr := siteEnabled(client, prefix); probeErr == nil && enabled {
			in.note.Call("bucket has a site; set `gitsocial config site set publish true` to keep maintaining it", 1, 1)
		}
		return false, false, nil, nil
	}
	// The area follows the fork heads, which no bucket ref names, so the skip marker does not gate it.
	forkArea := func() *ForkPullArea {
		return maintainSiteForks(in.ws, client, prefix, refs, in.cfg, in.forks, in.marks, func(msg string) { in.note.Call(msg, 0, 0) })
	}
	// HEAD goes before the marker check, so the skip digest and the code index of this pass read the default branch.
	if err := writeSiteHead(client, prefix, refs, in.head); err != nil {
		in.note.Call("site HEAD: "+err.Error(), 0, 0)
	}
	// A new avatar manifest moves the skip digest, so the sync runs before the marker check.
	if err := syncAvatarStore(client, prefix, in.avatarStore, in.progress); err != nil {
		return true, false, nil, fmt.Errorf("avatar store: %w", err)
	}
	// A changed file of records moves the skip digest, so the step runs before the marker check.
	syncSiteMarks(in)
	shellVersion, err := siteVersion()
	if err != nil {
		return true, false, nil, err
	}
	upToDate, digest := siteMaintenanceUpToDate(client, prefix, shellVersion, in.ov)
	if upToDate && !in.repairShell {
		in.note.Call("site up to date", 1, 1)
		return true, true, forkArea(), nil
	}
	// The marker covers a listing made before its check, so the pass builds from a listing made after it; the listing documents follow it.
	if refs, err = objstore.RebuildRefManifest(client, prefix, in.progress); err != nil {
		return true, false, nil, fmt.Errorf("site manifest: %w", err)
	}
	objstore.LogDumbTransportInfo(client, prefix, in.src, refs, false)
	// Shell first, so no reader sees data artifacts without an entry page, and the page layer writes the front page over its index.html.
	if in.repairShell {
		if err := uploadSiteFiles(client, prefix); err != nil {
			return true, false, nil, err
		}
	} else if err := ensureSiteShell(client, prefix); err != nil {
		return true, false, nil, err
	}
	if err := writeSitePMConfig(client, prefix, refs, in.src); err != nil {
		return true, false, nil, err
	}
	if err := writeSiteCustomization(client, prefix, refs, in.ov, in.src); err != nil {
		return true, false, nil, err
	}
	if err := writeSiteTags(client, prefix, refs, in.src); err != nil {
		return true, false, nil, err
	}
	defaultBranch, err := updateSiteItems(client, prefix, refs, in.src, in.progress)
	if err != nil {
		return true, false, nil, err
	}
	// The stats are best effort: the analytics page keeps the stats of the pass before.
	if err := writeSiteStats(client, prefix, refs, defaultBranch, in.src); err != nil {
		log.Debug("site stats skipped", "error", err)
	}
	// The page layer projects the item artifacts, and only a complete index: pages from a partial one would claim a wrong prefix.
	itemsPending := siteItemsBootstrapPending(client, prefix, refs)
	pagesPending, pagesState := itemsPending, ""
	if !itemsPending {
		if pagesPending, pagesState, err = rebuildSitePages(client, prefix, refs, defaultBranch, in.src, in.progress, in.ov); err != nil {
			return true, false, nil, err
		}
	} else if _, on := sitePagesEffective(in.cfg, in.cfgOK); on {
		in.note.Call("site pages: deferred (items index bootstrap in progress; push again or run `gitsocial push --site-only`)", 1, 1)
	}
	// The marker is written only after a pass with no failed step and no work left, so a skip never hides a step.
	complete = !itemsPending && !pagesPending
	if complete {
		writeSitePushState(client, prefix, shellVersion, digest, pagesState)
	}
	return true, complete, forkArea(), nil
}

// PostPushMaintenance runs the site pass of a push in the hook of the remote helper, on the refs that the helper reports, and logs its failures, since the refs are sent.
func PostPushMaintenance(ws gitmsg.Workspace, out objstore.PushOutcome, cacheDir string, forks ForkPullSource, marks MarkSource) {
	client, prefix := out.Client, out.Prefix
	// A thin bucket publishes no site, since the site reads a history it does not carry.
	if out.Thin {
		if enabled, _, probeErr := siteEnabled(client, prefix); probeErr == nil && enabled {
			fmt.Fprintf(os.Stderr, "gitsocial s3: thin fork bucket; its existing site is no longer maintained (detach with `gitsocial push --full`)\n")
		}
		return
	}
	// The helper runs as a git child, so the pushed objects are already in the local object database.
	src := objstore.NewLocalCommitSource(out.GitDir, "")
	defer src.Close()
	out.Progress.Call("maintenance: site artifacts", 0, 0)
	in, err := readPassInputs(client, prefix, out.Refs, out.Override, src)
	if err != nil {
		log.Warn("read site config", "error", err)
		return
	}
	in.avatarStore = workspaceAvatarStore(ws, cacheDir)
	in.progress, in.forks = out.Progress, forks
	in.marks, in.ws = marks, ws
	in.note = func(msg string, _, _ int) { fmt.Fprintf(os.Stderr, "gitsocial s3: %s\n", msg) }
	if _, _, _, err := sitePass(in); err != nil {
		fmt.Fprintf(os.Stderr, "gitsocial s3: site: %v\n", err)
	}
}
