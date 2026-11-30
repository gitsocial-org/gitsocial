// inherits.go - Memo sources a workspace inherits from: one state ref per identity at refs/gitmsg/memo/inherits/<hash>, whose message is the address, plus the managed list that fetches them
package memo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

const (
	inheritsRefPrefix = "refs/gitmsg/memo/inherits/"
	// InheritsListID is the social list memo manages on behalf of `inherit add`.
	// Surfaces in `social list ls` so users can see which sources are being
	// followed for memo inheritance; `inherit remove` cleans up its entries.
	InheritsListID   = "memo-inherits"
	inheritsListName = "Memo Inherits (auto-managed)"
)

// inheritRefPath returns the per-URL ref name for a normalized memo source URL.
func inheritRefPath(normalizedURL string) string {
	h := sha256.Sum256([]byte(normalizedURL))
	return inheritsRefPrefix + hex.EncodeToString(h[:6])
}

// ListInherits returns the identity of every memo source the workspace inherits from: of the address in the message of each live inherit ref, read in one for-each-ref; a read error is logged and gives none.
func ListInherits(ws gitmsg.Workspace) []string {
	tips, err := gitmsg.ReadStateTips(ws.Dir, inheritsRefPrefix)
	if err != nil {
		log.Warn("read memo inherits", "error", err)
		return nil
	}
	var out []string
	for _, tip := range tips {
		if resolve.StateRef(tip.Ref).Kind == "inherit" && resolve.StateLive(tip.Message) {
			out = append(out, protocol.NormalizeURL(strings.TrimSpace(tip.Message)))
		}
	}
	return out
}

// AddInherit registers a memo source by its address, keyed by its identity, true when it was not live, and adds the address to the managed `memo-inherits` list; a list error is only logged.
func AddInherit(ws gitmsg.Workspace, url string) Result[bool] {
	address := strings.TrimSpace(url)
	normalized := protocol.NormalizeURL(address)
	if normalized == "" {
		return result.Err[bool]("INVALID_ARGS", "invalid URL: "+url)
	}
	added, err := gitmsg.AddStateRef(ws.Dir, inheritRefPath(normalized), address+"\n")
	if err != nil {
		return result.Err[bool]("REF_WRITE_FAILED", fmt.Sprintf("add inherit: %s", err))
	}
	ensureInheritsListMember(ws, address)
	return result.Ok(added)
}

// RemoveInherit tombstones a memo source URL in the inherits ref set and removes it from the managed `memo-inherits` list. Idempotent.
func RemoveInherit(ws gitmsg.Workspace, url string) Result[bool] {
	normalized := protocol.NormalizeURL(url)
	if normalized == "" {
		return result.Ok(false)
	}
	removed, err := gitmsg.RemoveStateRef(ws.Dir, inheritRefPath(normalized))
	if err != nil {
		return result.Err[bool]("REF_WRITE_FAILED", fmt.Sprintf("remove inherit: %s", err))
	}
	// The list is cleaned up also when the inherit is not live, in case of partial state.
	removeFromInheritsList(ws, normalized)
	return result.Ok(removed)
}

// ensureInheritsListMember adds the address to the memo-inherits social list with
// --all-branches, creating the list on first use. Best-effort: failures are
// logged but don't abort the caller.
func ensureInheritsListMember(ws gitmsg.Workspace, address string) {
	if existing := social.GetList(ws, InheritsListID); !existing.Success || existing.Data == nil {
		if res := social.CreateList(ws, InheritsListID, inheritsListName); !res.Success {
			log.Debug("memo inherits list create failed", "error", res.Error.Message)
			return
		}
	}
	res := social.AddRepositoryToList(ws, InheritsListID, address, "", true)
	if !res.Success && res.Error.Code != "REPOSITORY_EXISTS" {
		log.Debug("memo inherits list add failed", "url", address, "error", res.Error.Message)
	}
}

// removeFromInheritsList strips the URL from the memo-inherits list.
// Best-effort: missing list / missing entry are silent.
func removeFromInheritsList(ws gitmsg.Workspace, normalizedURL string) {
	existing := social.GetList(ws, InheritsListID)
	if !existing.Success || existing.Data == nil {
		return
	}
	res := social.RemoveRepositoryFromList(ws, InheritsListID, normalizedURL)
	if !res.Success && res.Error.Code != "REPOSITORY_NOT_FOUND" {
		log.Debug("memo inherits list remove failed", "url", normalizedURL, "error", res.Error.Message)
	}
}

// IsInherited reports whether the given URL has a live inherits ref in the workspace.
func IsInherited(ws gitmsg.Workspace, url string) bool {
	normalized := protocol.NormalizeURL(url)
	if normalized == "" {
		return false
	}
	_, live := gitmsg.ReadStateRef(ws.Dir, inheritRefPath(normalized))
	return live
}

// InheritStatus is the last fetch of one inherited source, zero before its first fetch.
type InheritStatus struct {
	URL       string    `json:"url"`
	LastFetch time.Time `json:"last_fetch"`
}

// InheritsStatus reports the last fetch of each inherited memo source, read from core_repositories.
func InheritsStatus(ws gitmsg.Workspace) []InheritStatus {
	urls := ListInherits(ws)
	if len(urls) == 0 {
		return nil
	}
	repos, _ := cache.GetRepositories()
	repoMap := make(map[string]cache.Repository, len(repos))
	for _, r := range repos {
		repoMap[r.URL] = r
	}
	out := make([]InheritStatus, 0, len(urls))
	for _, u := range urls {
		s := InheritStatus{URL: u}
		if r, ok := repoMap[u]; ok && r.LastFetch.Valid {
			if t, err := time.Parse(time.RFC3339, r.LastFetch.String); err == nil {
				s.LastFetch = t
			}
		}
		out = append(out, s)
	}
	return out
}
