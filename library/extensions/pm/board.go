// board.go - Board configuration and board view logic
package pm

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// PMBranch is the branch PM content lives on; it is not configurable (GITPM.md).
const PMBranch = "gitmsg/pm"

// PMConfig represents the full PM configuration from refs/gitmsg/pm/config.
type PMConfig struct {
	Version   string          `json:"version"`
	Framework string          `json:"framework,omitempty"`
	Boards    []resolve.Board `json:"boards,omitempty"`
}

// BoardView represents the full board with all columns.
type BoardView struct {
	ID      string
	Name    string
	Columns []BoardColumn
}

// DefaultPMConfig returns the default PM configuration.
func DefaultPMConfig() PMConfig {
	return PMConfig{
		Version:   "0.1.0",
		Framework: "minimal",
	}
}

// GetPMConfig reads the full PM configuration from refs/gitmsg/pm/config.
func GetPMConfig(ws gitmsg.Workspace) PMConfig {
	raw, err := gitmsg.ReadExtConfig(ws.Dir, "pm")
	if err != nil || raw == nil {
		return DefaultPMConfig()
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return DefaultPMConfig()
	}
	var config PMConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return DefaultPMConfig()
	}
	if config.Version == "" {
		config.Version = "0.1.0"
	}
	return config
}

// ResolveBoardConfig derives board config from PMConfig through resolve.ResolveBoard.
func ResolveBoardConfig(config PMConfig, boardID string) resolve.Board {
	return resolve.ResolveBoard(config.Framework, config.Boards, boardID)
}

// GetBoardView builds the board view by grouping issues into columns.
func GetBoardView(ws gitmsg.Workspace) Result[BoardView] {
	return GetBoardViewByID(ws, "")
}

// GetBoardViewByID builds the board view for a specific board ID.
func GetBoardViewByID(ws gitmsg.Workspace, boardID string) Result[BoardView] {
	pmConfig := GetPMConfig(ws)
	boardConfig := ResolveBoardConfig(pmConfig, boardID)

	issueResult := GetIssuesWithForks(ws, nil, "", 1000)
	if !issueResult.Success {
		return result.Err[BoardView]("QUERY_FAILED", issueResult.Error.Message)
	}

	// Build columns from board config
	columns := make([]BoardColumn, len(boardConfig.Columns))
	filters := make([]string, len(boardConfig.Columns))
	for i, col := range boardConfig.Columns {
		columns[i] = BoardColumn{
			Name:  col.Name,
			Label: col.Filter,
			WIP:   col.WIP,
		}
		filters[i] = col.Filter
	}

	for _, issue := range issueResult.Data {
		if col := resolve.BoardColumn(IssueFields(issue), filters); col >= 0 {
			columns[col].Issues = append(columns[col].Issues, issue)
		}
	}

	return result.Ok(BoardView{
		ID:      boardConfig.ID,
		Name:    boardConfig.Name,
		Columns: columns,
	})
}

// IssueFields returns the header fields of an issue that the board and lane rules of resolve read: its state, labels and assignees.
func IssueFields(issue Issue) map[string]string {
	labels := make([]string, len(issue.Labels))
	for i, l := range issue.Labels {
		labels[i] = l.Value
		if l.Scope != "" {
			labels[i] = l.Scope + "/" + l.Value
		}
	}
	return map[string]string{"state": string(issue.State), "labels": strings.Join(labels, ","), "assignees": strings.Join(issue.Assignees, ",")}
}

// SavePMConfig saves the PM configuration to refs/gitmsg/pm/config and keeps each stored key that PMConfig does not own.
func SavePMConfig(ws gitmsg.Workspace, config PMConfig) error {
	if config.Version == "" {
		config.Version = "0.1.0"
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	var owned map[string]interface{}
	if err := json.Unmarshal(data, &owned); err != nil {
		return err
	}
	stored, err := gitmsg.ReadExtConfig(ws.Dir, "pm")
	if err != nil {
		return fmt.Errorf("read pm config: %w", err)
	}
	raw := make(map[string]interface{}, len(stored)+len(owned))
	for key, value := range stored {
		raw[key] = value
	}
	for _, key := range []string{"version", "framework", "boards"} {
		delete(raw, key)
	}
	for key, value := range owned {
		raw[key] = value
	}
	return gitmsg.WriteExtConfig(ws.Dir, "pm", raw)
}

// SetBoardConfig saves or updates a board configuration.
func SetBoardConfig(ws gitmsg.Workspace, boardConfig resolve.Board) error {
	config := GetPMConfig(ws)
	// Find and update existing board or append new one
	found := false
	for i, b := range config.Boards {
		if b.ID == boardConfig.ID {
			config.Boards[i] = boardConfig
			found = true
			break
		}
	}
	if !found {
		config.Boards = append(config.Boards, boardConfig)
	}
	return SavePMConfig(ws, config)
}
