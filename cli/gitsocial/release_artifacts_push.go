// release_artifacts_push.go - CLI command to push release artifacts to an s3 remote's bucket
package main

import (
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
)

// newReleaseArtifactsPushCmd creates the `release artifacts push` command.
func newReleaseArtifactsPushCmd() *cobra.Command {
	var remote string

	cmd := &cobra.Command{
		Use:   "push <version> <file...>",
		Short: "Upload release artifacts to the bucket",
		Long: `Upload a release's artifact files as plain objects to the s3 push remote's
bucket at artifacts/<version>/<filename>, maintain artifacts/latest.txt (the
newest non-prerelease version pushed), and set artifact-url on the release
record when it has none or names another key under artifacts/ of the site.
Re-pushing a version overwrites its objects.

The full download URL for each file is <site url>/artifacts/<version>/<filename>,
derived from the remote's effective site url (` + "`gitsocial config site set url ...`" + `,
overridable per remote).

<version> is the tag or the version of a release, with or without a leading
v. The objects are at the version of that release, or at the text without a
leading v when no release has it.`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := release.PushArtifacts(ws, args[0], args[1:], remote)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			}
			PrintSuccess(cmd, fmt.Sprintf("Pushed %d artifact(s) for %s to %s", len(result.Data.Files), result.Data.Version, result.Data.Remote))
			for _, f := range result.Data.Files {
				fmt.Fprintf(cmd.OutOrStdout(), "  %s/%s  (%s)\n", result.Data.BaseURL, f.Filename, release.FormatSize(f.Size))
			}
			if result.Data.LatestAdvanced {
				fmt.Fprintf(cmd.OutOrStdout(), "latest.txt → %s\n", result.Data.Version)
			}
			if result.Data.RecordUpdated {
				fmt.Fprintf(cmd.OutOrStdout(), "Release record updated: artifact-url = %s\n", result.Data.BaseURL)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&remote, "remote", "", "Target remote, default the push remote")
	return cmd
}
