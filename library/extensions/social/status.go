// status.go - Social extension status and time formatting utilities
package social

import (
	"fmt"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
)

// FormatRelativeTime formats a time as a human-readable string relative to the time of the workspace value.
func FormatRelativeTime(ws gitmsg.Workspace, t time.Time) string {
	return relativeTime(ws, t, false)
}

// relativeTime renders the time from t to the time of the value, short for the CLI log line and long as a sentence.
func relativeTime(ws gitmsg.Workspace, t time.Time, short bool) string {
	d := ws.Now.Sub(t)
	unit := func(n int, abbrev, name string) string {
		if short {
			return fmt.Sprintf("%d%s ago", n, abbrev)
		}
		if n == 1 {
			return "1 " + name + " ago"
		}
		return fmt.Sprintf("%d %ss ago", n, name)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return unit(int(d.Minutes()), "m", "minute")
	case d < 24*time.Hour:
		return unit(int(d.Hours()), "h", "hour")
	case short && d >= 7*24*time.Hour:
		return t.Format("Jan 2, 2006")
	default:
		return unit(int(d.Hours()/24), "d", "day")
	}
}

type StatusData struct {
	Branch        string          `json:"branch"`
	Unpushed      *UnpushedCounts `json:"unpushed,omitempty"`
	LastFetch     time.Time       `json:"lastFetch,omitempty"`
	Lists         []ListInfo      `json:"lists"`
	Items         int             `json:"items"`
	FromLists     int             `json:"fromLists"`
	FromWorkspace int             `json:"fromWorkspace"`
}

type UnpushedCounts struct {
	Posts int `json:"posts"`
	Lists int `json:"lists"`
}

type ListInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Repos int    `json:"repos"`
}

// Status returns the current social extension status for a workspace.
func Status(ws gitmsg.Workspace, cacheDir string) Result[StatusData] {
	if !gitmsg.IsExtInitialized(ws.Dir, "social") {
		return failure[StatusData]("NOT_INITIALIZED", "social extension not initialized: run gitsocial social init")
	}
	branch := gitmsg.GetExtBranch(ws.Dir, "social")

	data := StatusData{
		Branch: branch,
		Lists:  []ListInfo{},
	}

	if unpushed, err := gitmsg.GetUnpushedCounts(ws.Dir, branch, ""); err != nil {
		log.Debug("get unpushed counts failed", "error", err)
	} else if unpushed != nil && (unpushed.Posts > 0 || unpushed.Lists > 0) {
		data.Unpushed = &UnpushedCounts{
			Posts: unpushed.Posts,
			Lists: unpushed.Lists,
		}
	}

	if lastFetch, err := cache.GetLastFetch(); err != nil {
		log.Debug("get last fetch time failed", "error", err)
	} else if !lastFetch.IsZero() {
		data.LastFetch = lastFetch
	}

	names, err := gitmsg.EnumerateLists(ws.Dir, "social")
	if err == nil {
		for _, name := range names {
			listData, err := gitmsg.ReadList(ws.Dir, "social", name)
			if err != nil || listData == nil {
				continue
			}
			data.Lists = append(data.Lists, ListInfo{
				ID:    listData.ID,
				Name:  listData.Name,
				Repos: len(listData.Repositories),
			})
		}
	}

	if extStats, err := cache.GetExtensionStats("social"); err != nil {
		log.Debug("get extension stats failed", "error", err)
	} else if extStats != nil {
		data.Items = extStats.Items
		data.FromWorkspace = extStats.BySource[string(ws.RepoURL)]
		members, err := listRepositories(ws)
		if err != nil {
			log.Debug("get list repositories failed", "error", err)
		}
		for _, repoURL := range members {
			data.FromLists += extStats.BySource[string(repoURL)]
		}
	}

	return success(data)
}
