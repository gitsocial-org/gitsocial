// view_config_test.go - The framework picker writes only the framework
package tuipm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestConfigView_frameworkKeepsKeys: the framework picker changes the framework and keeps each other key of the pm config.
func TestConfigView_frameworkKeepsKeys(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatal(err)
	}
	workdir := testutil.CopyRepo(t, template)
	if err := gitmsg.WriteExtConfig(workdir, "pm", map[string]interface{}{"version": "0.1.0", "framework": "kanban", "branch": "gitmsg/pm", "team-key": "kept"}); err != nil {
		t.Fatal(err)
	}
	v := newConfigView(workdir)
	v.framework = "kanban"
	v.cursor = v.frameworkIndex("scrum")
	if msg := v.selectFramework()().(pmConfigSavedMsg); msg.Err != "" {
		t.Fatalf("selectFramework: %s", msg.Err)
	}
	gitmsg.InvalidateExtConfig(workdir, "pm")
	config, _ := gitmsg.ReadExtConfig(workdir, "pm")
	if config["framework"] != "scrum" || config["branch"] != "gitmsg/pm" || config["team-key"] != "kept" {
		t.Errorf("pm config after the picker = %v, want scrum with branch and team-key", config)
	}
}
