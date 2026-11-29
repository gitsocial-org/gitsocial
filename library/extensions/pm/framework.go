// framework.go - Framework definitions for PM workflows
package pm

import (
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// GetFramework returns a framework of resolve.Frameworks by name, or nil if not found.
func GetFramework(name string) *resolve.Framework {
	for _, f := range resolve.Frameworks() {
		if f.Name == name {
			return &f
		}
	}
	return nil
}

// ListFrameworks returns the names of resolve.Frameworks.
func ListFrameworks() []string {
	all := resolve.Frameworks()
	names := make([]string, 0, len(all))
	for _, f := range all {
		names = append(names, f.Name)
	}
	return names
}

// FrameworkFeatures returns which features are enabled for the current framework.
func FrameworkFeatures(ws gitmsg.Workspace) (milestones bool, sprints bool) {
	config := GetPMConfig(ws)
	fw := GetFramework(config.Framework)
	if fw == nil {
		fw = GetFramework("minimal")
	}
	return fw.HasMilestones, fw.HasSprints
}
