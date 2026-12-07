// util_history_diff.go - Shared loader for PM history diff views
package tuipm

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// loadPMHistoryVersionsKey returns a loader that reads the route param under paramKey,
// loads the message history, and projects each version to a DiffVersion.
func loadPMHistoryVersionsKey(paramKey string) tuicore.LoadDiffVersionsFunc {
	return func(workdir string, params map[string]string) ([]tuicore.DiffVersion, error) {
		id := params[paramKey]
		if id == "" {
			return nil, fmt.Errorf("missing %s", paramKey)
		}
		parsed := protocol.ParseRef(id)
		if parsed.Value == "" {
			return nil, fmt.Errorf("invalid ref: %s", id)
		}
		branch := parsed.Branch
		if branch == "" {
			branch = pm.PMBranch
		}
		ref := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, branch)
		versions, err := gitmsg.GetHistory(ref, gitmsg.ReadWorkspace(workdir).RepoURL)
		if err != nil {
			return nil, err
		}
		return tuicore.MessageDiffVersions(versions), nil
	}
}
