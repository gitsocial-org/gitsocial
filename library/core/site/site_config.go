// site_config.go - push-maintained static-site PM board config artifact.
//
// The repo's PM config lives at refs/gitmsg/pm/config as a commit whose message
// is the pm.Config JSON (see extensions/pm/board.go). The static reader cannot
// resolve a board from a raw config the way the TUI does, so this resolves the
// configured board (framework columns or a custom board) at push time and emits
// it as .gitsocial/site/pm-config.json alongside the other mutable site
// artifacts. The reader loads it (no-cache, refreshed on every push) and drives
// its board columns from it, falling back to the built-in minimal default when
// the artifact is absent.

package site

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// siteConfigKey is the resolved PM board config the static site reads.
const siteConfigKey = ".gitsocial/site/pm-config.json"

// sitePMConfig is the raw PM config as stored at refs/gitmsg/pm/config; only the fields the site's board needs are kept.
type sitePMConfig struct {
	Framework string          `json:"framework,omitempty"`
	Boards    []resolve.Board `json:"boards,omitempty"`
}

// siteResolvedBoard is the resolved board the reader consumes: a board name and its ordered columns, the default lane field, and whether the framework has milestones and sprints.
type siteResolvedBoard struct {
	Name            string           `json:"name"`
	Columns         []resolve.Column `json:"columns"`
	DefaultSwimlane string           `json:"defaultSwimlane,omitempty"`
	Milestones      bool             `json:"milestones"`
	Sprints         bool             `json:"sprints"`
}

// resolveSiteBoard derives the board the site shows from a pm.Config through resolve.ResolveBoard, with the features of its framework, minimal for an unknown one.
func resolveSiteBoard(cfg sitePMConfig) siteResolvedBoard {
	resolved := resolve.ResolveBoard(cfg.Framework, cfg.Boards, "")
	board := siteResolvedBoard{Name: resolved.Name, Columns: append([]resolve.Column{}, resolved.Columns...), DefaultSwimlane: resolved.DefaultSwimlane}
	for _, fw := range resolve.Frameworks() {
		if fw.Name == cmp.Or(cfg.Framework, "minimal") {
			board.Milestones, board.Sprints = fw.HasMilestones, fw.HasSprints
		}
	}
	return board
}

// readSitePMConfig resolves refs/gitmsg/pm/config and parses its pm.Config
// JSON, reading the commit from the local odb when src is available (nil =
// bucket-only) and otherwise from the bucket — loose key or, on a sealed
// bucket, the pack map. Returns ok=false (no error) when the ref is absent,
// the object is missing/not a commit, or the message is not valid config JSON —
// the caller then omits the artifact (reader falls back to the minimal default).
func readSitePMConfig(client *objstore.Client, prefix string, refs map[string]string, src *objstore.LocalCommitSource) (sitePMConfig, bool, error) {
	sha, present := refs["refs/gitmsg/pm/config"]
	if !present || len(sha) != 40 {
		return sitePMConfig{}, false, nil
	}
	c, err := getCommit(src, client, prefix, sha)
	if err != nil {
		return sitePMConfig{}, false, err
	}
	var cfg sitePMConfig
	if json.Unmarshal([]byte(strings.TrimSpace(c.item.Message)), &cfg) != nil {
		return sitePMConfig{}, false, nil
	}
	return cfg, true, nil
}

// writeSitePMConfig publishes the resolved PM board at .gitsocial/site/pm-config.json
// after every push, so the static board honors the repo's config. Absent config
// deletes the artifact (reader falls back to the minimal default). Best-effort by
// contract; written on the same refs-moved path that maintains refs.json.
func writeSitePMConfig(client *objstore.Client, prefix string, refs map[string]string, src *objstore.LocalCommitSource) error {
	cfg, ok, err := readSitePMConfig(client, prefix, refs, src)
	if err != nil {
		return err
	}
	if !ok {
		return client.Delete(prefix + siteConfigKey)
	}
	board := resolveSiteBoard(cfg)
	data, err := json.Marshal(board)
	if err != nil {
		return fmt.Errorf("marshal site pm config: %w", err)
	}
	if err := client.PutWithHeaders(prefix+siteConfigKey, data, map[string]string{"Content-Type": "application/json"}); err != nil {
		return fmt.Errorf("upload %s: %w", siteConfigKey, err)
	}
	return nil
}
