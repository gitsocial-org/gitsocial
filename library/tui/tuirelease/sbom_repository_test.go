// sbom_repository_test.go - The SBOM summary of a release of another repository
package tuirelease

import (
	tea "charm.land/bubbletea/v2"

	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestReleaseViews_sbomOfTheRepositoryOfTheRelease: the detail and the SBOM view read the summary of a release of another repository under that repository, as the CLI does.
func TestReleaseViews_sbomOfTheRepositoryOfTheRelease(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	const otherURL = "https://example.com/team/lib"
	const hash, version = "5b0000000001", "1.0.0"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: otherURL, Branch: release.ReleaseBranch, AuthorName: "Author", AuthorEmail: "bob@example.com", Message: "Lib 1.0.0", Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: otherURL, Hash: hash, Branch: release.ReleaseBranch, Tag: "v" + version, Version: version, SBOM: "sbom.json"}); err != nil {
		t.Fatalf("InsertReleaseItem: %v", err)
	}
	for repo, format := range map[string]string{releaseListURL: "of-the-workspace", otherURL: "of-the-release"} {
		if err := cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO release_sbom_cache (repo_url, version, format, packages, generator, licenses_json, generated, items_json, cached_at) VALUES (?, ?, ?, 1, '', '{}', '', '[]', '')`, repo, version, format)
			return err
		}); err != nil {
			t.Fatalf("insert sbom row: %v", err)
		}
	}
	id := protocol.CreateRef(protocol.RefTypeCommit, hash, otherURL, release.ReleaseBranch)
	detail := newReleaseDetailView(workdir)
	sbom := newReleaseSBOMView(workdir)
	for _, c := range []struct {
		name string
		view interface {
			tuicore.View
			Activate(*tuicore.State) tea.Cmd
		}
		loc     tuicore.Location
		summary func() *release.SBOMSummary
	}{
		{"detail", detail, tuicore.LocReleaseDetail(id), func() *release.SBOMSummary { return detail.sbomSummary }},
		{"sbom", sbom, tuicore.LocReleaseSBOM(id), func() *release.SBOMSummary { return sbom.sbomSummary }},
	} {
		state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(c.loc)}
		runList(c.view, state, c.view.Activate(state))
		if got := c.summary(); got == nil || got.Format != "of-the-release" {
			t.Errorf("%s: summary = %+v, want the one of the repository of the release", c.name, got)
		}
	}
}
