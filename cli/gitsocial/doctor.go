// doctor.go - CLI command that checks the setup of the repository
package main

import (
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
)

// newDoctorCmd creates the command that checks the setup of the repository.
func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "doctor",
		Annotations: needs(needsRepository),
		Short:       "Check the setup of this repository",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			checks := client.Doctor(cfg.Workspace, cfg.CacheDir)
			if cfg.JSONOutput {
				if err := PrintJSON(cmd, map[string]any{"checks": checks}); err != nil {
					return err
				}
			} else {
				printDoctor(cmd.OutOrStdout(), checks)
			}
			if slices.ContainsFunc(checks, func(c client.DoctorCheck) bool { return c.Status == client.DoctorError }) {
				return exit(ExitError)
			}
			return nil
		},
	}
}

// printDoctor writes one line for each entry, the repair of a problem below it, and the count of the problems.
func printDoctor(out io.Writer, checks []client.DoctorCheck) {
	marks := map[string]string{client.DoctorOK: "✓", client.DoctorWarning: "!", client.DoctorError: "✗"}
	counts := map[string]int{}
	for _, c := range checks {
		counts[c.Status]++
		subject := ""
		if c.Subject != "" {
			subject = c.Subject + ": "
		}
		fmt.Fprintf(out, "%s %s: %s%s\n", marks[c.Status], c.Check, subject, c.Result)
		if c.Repair != "" {
			fmt.Fprintf(out, "    repair: %s\n", c.Repair)
		}
	}
	if counts[client.DoctorOK] == len(checks) {
		fmt.Fprintln(out, "No problems found")
		return
	}
	errors, warnings := counts[client.DoctorError], counts[client.DoctorWarning]
	fmt.Fprintf(out, "%d error%s, %d warning%s\n", errors, plural(errors), warnings, plural(warnings))
}
