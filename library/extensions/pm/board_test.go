// board_test.go - Tests for the pm config and the board of ResolveBoardConfig
package pm

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestDefaultPMConfig(t *testing.T) {
	config := DefaultPMConfig()
	if config.Version != "0.1.0" {
		t.Errorf("Version = %q, want %q", config.Version, "0.1.0")
	}
	if config.Framework != "minimal" {
		t.Errorf("Framework = %q, want %q", config.Framework, "minimal")
	}
}

func TestResolveBoardConfig_customBoard(t *testing.T) {
	config := PMConfig{
		Boards: []resolve.Board{
			{ID: "custom", Name: "My Board", Columns: []resolve.Column{{Name: "Todo", Filter: "state:open"}}},
		},
	}
	board := ResolveBoardConfig(config, "custom")
	if board.ID != "custom" {
		t.Errorf("ID = %q, want %q", board.ID, "custom")
	}
	if board.Name != "My Board" {
		t.Errorf("Name = %q, want %q", board.Name, "My Board")
	}
}

func TestResolveBoardConfig_firstBoard(t *testing.T) {
	config := PMConfig{
		Boards: []resolve.Board{
			{ID: "first", Name: "First"},
			{ID: "second", Name: "Second"},
		},
	}
	board := ResolveBoardConfig(config, "")
	if board.ID != "first" {
		t.Errorf("ID = %q, want %q (first board)", board.ID, "first")
	}
}

func TestResolveBoardConfig_framework(t *testing.T) {
	config := PMConfig{Framework: "kanban"}
	board := ResolveBoardConfig(config, "")
	if board.ID != "kanban" {
		t.Errorf("ID = %q, want %q", board.ID, "kanban")
	}
	if len(board.Columns) != 4 {
		t.Errorf("len(Columns) = %d, want 4", len(board.Columns))
	}
}

func TestResolveBoardConfig_default(t *testing.T) {
	config := PMConfig{}
	board := ResolveBoardConfig(config, "")
	if board.ID != "default" {
		t.Errorf("ID = %q, want %q (default fallback)", board.ID, "default")
	}
}

func TestResolveBoardConfig_unknownBoardID(t *testing.T) {
	config := PMConfig{
		Framework: "scrum",
		Boards:    []resolve.Board{{ID: "first", Name: "First"}},
	}
	// Unknown ID falls through to first board
	board := ResolveBoardConfig(config, "nonexistent")
	if board.ID != "first" {
		t.Errorf("ID = %q, want %q (first board fallback)", board.ID, "first")
	}
}

func TestResolveBoardConfig_frameworkUnknown(t *testing.T) {
	config := PMConfig{Framework: "nonexistent"}
	board := ResolveBoardConfig(config, "")
	if board.ID != "default" {
		t.Errorf("unknown framework should return default board, got ID = %q", board.ID)
	}
}

// TestIssueFields_assignees checks that IssueFields carries the state, the labels and the assignees that the lane rule of resolve reads.
func TestIssueFields_assignees(t *testing.T) {
	issue := Issue{ItemHead: resolve.ItemHead{Labels: []string{"priority/high"}}, State: StateOpen, Assignees: []string{"bob@example.com", "carol@example.com"}}
	fields := IssueFields(issue)
	if got := resolve.LaneValue(fields, resolve.Author{}, "assignees"); got != "bob@example.com" {
		t.Errorf("LaneValue(assignees) = %q, want the first assignee", got)
	}
	if fields["state"] != "open" || fields["labels"] != "priority/high" {
		t.Errorf("IssueFields() = %v, want the state and the labels", fields)
	}
}

// TestSetBoardConfig_keepsOtherKeys: a board write through SavePMConfig keeps each stored key that PMConfig does not own.
func TestSetBoardConfig_keepsOtherKeys(t *testing.T) {
	workdir := cloneFixture(t)
	ws := gitmsg.ReadWorkspace(workdir)
	if err := gitmsg.WriteExtConfig(workdir, "pm", map[string]interface{}{"version": "0.1.0", "framework": "kanban", "branch": "gitmsg/pm", "team-key": "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := SetBoardConfig(ws, resolve.Board{ID: "team", Name: "Team"}); err != nil {
		t.Fatalf("SetBoardConfig: %v", err)
	}
	gitmsg.InvalidateExtConfig(workdir, "pm")
	config, _ := gitmsg.ReadExtConfig(workdir, "pm")
	if config["branch"] != "gitmsg/pm" || config["team-key"] != "kept" || config["framework"] != "kanban" || config["boards"] == nil {
		t.Errorf("pm config after SetBoardConfig = %v, want branch, team-key, framework and the board", config)
	}
}

// TestSavePMConfig_refusesAnUnreadableConfig: a save and a board write over a pm config that cannot be read give the error and write nothing, and the reader gives the default.
func TestSavePMConfig_refusesAnUnreadableConfig(t *testing.T) {
	workdir := cloneFixture(t)
	ws := gitmsg.ReadWorkspace(workdir)
	if err := gitmsg.WriteExtConfig(workdir, "pm", map[string]interface{}{"framework": "kanban", "team-key": "kept"}); err != nil {
		t.Fatal(err)
	}
	testutil.DamageExtConfig(t, workdir, "pm")
	gitmsg.InvalidateExtConfig(workdir, "pm")
	before := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/pm/config"))
	if err := SavePMConfig(ws, PMConfig{Framework: "scrum"}); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/pm/config") {
		t.Errorf("SavePMConfig() error = %v, want the error of the read", err)
	}
	if err := SetBoardConfig(ws, resolve.Board{ID: "team", Name: "Team"}); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/pm/config") {
		t.Errorf("SetBoardConfig() error = %v, want the error of the read", err)
	}
	if after := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/pm/config")); after != before {
		t.Errorf("the pm config ref moved from %s to %s", before, after)
	}
	if got := GetPMConfig(ws); got.Framework != DefaultPMConfig().Framework {
		t.Errorf("GetPMConfig() = %+v, want the default", got)
	}
}
