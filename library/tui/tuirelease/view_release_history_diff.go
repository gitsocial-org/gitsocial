// view_release_history_diff.go - History diff view for releases
package tuirelease

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// newReleaseHistoryDiffView creates a HistoryDiffView wired to release history.
func newReleaseHistoryDiffView(workdir string) *tuicore.HistoryDiffView {
	return tuicore.NewHistoryDiffView(workdir, tuicore.HistoryDiffConfig{
		Context:   tuicore.ReleaseHistoryDiff,
		TitleIcon: protocol.TypeGlyph("release", ""),
		Title:     "Release Diff",
		Load:      loadReleaseHistoryVersions,
	})
}

// loadReleaseHistoryVersions reads "releaseID" from route params, loads message
// history, and projects each version to a DiffVersion.
func loadReleaseHistoryVersions(workdir string, params map[string]string) ([]tuicore.DiffVersion, error) {
	id := params["releaseID"]
	if id == "" {
		return nil, fmt.Errorf("no release in the route")
	}
	parsed := protocol.ParseRef(id)
	if parsed.Value == "" {
		return nil, fmt.Errorf("invalid ref: %s", id)
	}
	branch := parsed.Branch
	if branch == "" {
		branch = release.ReleaseBranch
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, branch)
	versions, err := gitmsg.GetHistory(ref, gitmsg.ReadWorkspace(workdir).RepoURL)
	if err != nil {
		return nil, err
	}
	out := make([]tuicore.DiffVersion, 0, len(versions))
	total := len(versions)
	for i, ver := range versions {
		out = append(out, tuicore.DiffVersion{
			ID:        ver.ID,
			Label:     releaseVersionLabel(i, total, ver.EditOf != ""),
			Content:   tuicore.DiffContentWithMetadata(ver.Fields, ver.IsRetracted, ver.Content),
			Author:    ver.AuthorName,
			Email:     ver.AuthorEmail,
			Timestamp: ver.Timestamp,
		})
	}
	// gitmsg.GetHistory returns DESC; reverse to ASC.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// releaseVersionLabel mirrors tuicore.VersionLabel for DESC-ordered version slices.
func releaseVersionLabel(descIdx, total int, hasEditOf bool) string {
	if descIdx == 0 {
		return "latest"
	}
	if descIdx == total-1 && !hasEditOf {
		return "original"
	}
	return fmt.Sprintf("v%d", total-descIdx)
}
