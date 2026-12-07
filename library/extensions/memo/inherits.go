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

// inheritRefPath returns the per-URL ref name for the identity of a memo source.
func inheritRefPath(identity protocol.RepoID) string {
	h := sha256.Sum256([]byte(identity))
	return inheritsRefPrefix + hex.EncodeToString(h[:6])
}

// ListInherits returns the identity of every memo source the workspace inherits from, one time each: of the address in the message of each live inherit ref, read in one for-each-ref; a read error is logged and gives none.
func ListInherits(ws gitmsg.Workspace) []protocol.RepoID {
	var out []protocol.RepoID
	seen := map[protocol.RepoID]bool{}
	for _, tip := range liveInherits(ws) {
		identity := protocol.NormalizeURL(strings.TrimSpace(tip.Message))
		if !seen[identity] {
			seen[identity] = true
			out = append(out, identity)
		}
	}
	return out
}

// liveInherits returns each live inherit ref with its message; a workspace that is no repository has none, and a read error is logged and gives none.
func liveInherits(ws gitmsg.Workspace) []resolve.StateTip {
	if !ws.Repository {
		return nil
	}
	tips, err := gitmsg.ReadStateTips(ws.Dir, inheritsRefPrefix)
	if err != nil {
		log.Warn("read memo inherits", "error", err)
		return nil
	}
	var out []resolve.StateTip
	for _, tip := range tips {
		if resolve.StateRef(tip.Ref).Kind == "inherit" && resolve.StateLive(tip.Message) {
			out = append(out, tip)
		}
	}
	return out
}

// inheritRefsFor returns each live inherit ref whose address has the identity, with its message, a ref keyed under an older identity rule included.
func inheritRefsFor(ws gitmsg.Workspace, identity protocol.RepoID) []resolve.StateTip {
	var refs []resolve.StateTip
	for _, tip := range liveInherits(ws) {
		if protocol.NormalizeURL(strings.TrimSpace(tip.Message)) == identity {
			refs = append(refs, tip)
		}
	}
	return refs
}

// AddInherit registers a memo source by its address with no user information, keyed by its identity, true when it wrote an inherit ref, and adds the address to the managed `memo-inherits` list; a list error is only logged. An address with a # is refused before any write. A live inherit is left as it is, but one whose stored address has user information is written again without it. The second value is true when it wrote an address and removed user information.
func AddInherit(ws gitmsg.Workspace, typed string) (Result[bool], bool) {
	if strings.Contains(typed, "#") {
		return result.Err[bool]("INVALID_ARGUMENT", "the address has a #: give the repository address alone, an inherit follows all branches"), false
	}
	address, stripped := protocol.StripUserInformation(protocol.Address(strings.TrimSpace(typed)))
	normalized := protocol.IdentityOf(address)
	if normalized == "" {
		return result.Err[bool]("INVALID_ARGUMENT", "invalid URL: "+string(address)), false
	}
	refs := inheritRefsFor(ws, normalized)
	var withCredentials []resolve.StateTip
	for _, ref := range refs {
		if _, removed := protocol.StripUserInformation(protocol.Address(strings.TrimSpace(ref.Message))); removed {
			withCredentials = append(withCredentials, ref)
		}
	}
	added := false
	if len(refs) == len(withCredentials) {
		for _, ref := range withCredentials {
			if _, err := gitmsg.RemoveStateRef(ws.Dir, ref.Ref); err != nil {
				return result.Err[bool]("REF_WRITE_FAILED", fmt.Sprintf("add inherit: %s", err)), false
			}
			address, _ = protocol.StripUserInformation(protocol.Address(strings.TrimSpace(ref.Message)))
		}
		var err error
		if added, err = gitmsg.AddStateRef(ws.Dir, inheritRefPath(normalized), string(address)+"\n"); err != nil {
			return result.Err[bool]("REF_WRITE_FAILED", fmt.Sprintf("add inherit: %s", err)), false
		}
	}
	listStripped := ensureInheritsListMember(ws, string(address))
	return result.Ok(added), added && (stripped || len(withCredentials) > 0) || listStripped
}

// RemoveInherit tombstones each live inherit ref of the identity of a URL and removes it from the managed `memo-inherits` list. Idempotent.
func RemoveInherit(ws gitmsg.Workspace, typed string) Result[bool] {
	normalized := protocol.NormalizeURL(typed)
	if normalized == "" {
		return result.Ok(false)
	}
	removed := false
	for _, ref := range inheritRefsFor(ws, normalized) {
		wrote, err := gitmsg.RemoveStateRef(ws.Dir, ref.Ref)
		if err != nil {
			return result.Err[bool]("REF_WRITE_FAILED", fmt.Sprintf("remove inherit: %s", err))
		}
		removed = removed || wrote
	}
	// The list is cleaned up also when the inherit is not live, in case of partial state.
	removeFromInheritsList(ws, normalized)
	return result.Ok(removed)
}

// ensureInheritsListMember adds the address to the memo-inherits social list with
// --all-branches, creating the list on first use, and reports if it stored a member and removed user information. Best-effort: failures are
// logged but don't abort the caller.
func ensureInheritsListMember(ws gitmsg.Workspace, address string) bool {
	if existing := social.GetList(ws, InheritsListID); !existing.Success || existing.Data == nil {
		if res := social.CreateList(ws, InheritsListID, inheritsListName); !res.Success {
			log.Debug("memo inherits list create failed", "error", res.Error.Message)
			return false
		}
	}
	res, stripped := social.AddRepositoryToList(ws, InheritsListID, address, "", true)
	if !res.Success && res.Error.Code != "REPOSITORY_EXISTS" {
		log.Debug("memo inherits list add failed", "url", address, "error", res.Error.Message)
	}
	return stripped
}

// removeFromInheritsList strips the URL from the memo-inherits list.
// Best-effort: missing list / missing entry are silent.
func removeFromInheritsList(ws gitmsg.Workspace, identity protocol.RepoID) {
	existing := social.GetList(ws, InheritsListID)
	if !existing.Success || existing.Data == nil {
		return
	}
	res := social.RemoveRepositoryFromList(ws, InheritsListID, string(identity))
	if !res.Success && res.Error.Code != "REPOSITORY_NOT_FOUND" {
		log.Debug("memo inherits list remove failed", "url", identity, "error", res.Error.Message)
	}
}

// IsInherited reports whether the identity of the given URL has a live inherits ref in the workspace.
func IsInherited(ws gitmsg.Workspace, typed string) bool {
	normalized := protocol.NormalizeURL(typed)
	return normalized != "" && len(inheritRefsFor(ws, normalized)) > 0
}

// InheritStatus is the last fetch of one inherited source, zero before its first fetch.
type InheritStatus struct {
	URL       protocol.RepoID `json:"url"`
	LastFetch time.Time       `json:"last_fetch"`
}

// InheritsStatus reports the last fetch of each inherited memo source, read from core_repositories.
func InheritsStatus(ws gitmsg.Workspace) []InheritStatus {
	urls := ListInherits(ws)
	if len(urls) == 0 {
		return nil
	}
	repos, _ := cache.GetRepositories()
	repoMap := make(map[protocol.RepoID]cache.Repository, len(repos))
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
