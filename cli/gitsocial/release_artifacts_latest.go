// release_artifacts_latest.go - CLI command to show and repair artifacts/latest.txt of an s3 remote
package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
)

// newReleaseArtifactsLatestCmd creates the `release artifacts latest` command.
func newReleaseArtifactsLatestCmd() *cobra.Command {
	var remote string
	var update bool

	cmd := &cobra.Command{
		Use:   "latest",
		Short: "Show or repair artifacts/latest.txt",
		Long: `Show the version in artifacts/latest.txt of the s3 push remote's bucket, and
the version that the release records give: the highest stable version of a
live release of this repository that has objects under artifacts/<version>/.

--update writes that version to latest.txt. It writes nothing when the file
is correct, and deletes the file when no release has objects. It refuses
when the file names a version that has objects and no release record in the
cache: run gitsocial fetch, or create the record, then run it again. Run it
after a retraction of the latest release, or after an edit that makes it a
prerelease.

Examples:
  gitsocial release artifacts latest
  gitsocial release artifacts latest --update --remote r2`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			// The records come from the cache, so a failed sync stops the command before it reads the bucket.
			if _, err := client.SyncWorkspaceLocal(gitmsg.ReadWorkspace(cfg.WorkDir)); err != nil {
				PrintError(cmd, "sync workspace: "+err.Error())
				return exit(ExitError)
			}
			check := release.ReadLatest
			if update {
				check = release.UpdateLatest
			}
			res := check(gitmsg.ReadWorkspace(cfg.WorkDir), remote)
			if !res.Success {
				PrintError(cmd, res.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			out := cmd.OutOrStdout()
			switch {
			case res.Data.Written && res.Data.Latest == "":
				PrintSuccess(cmd, fmt.Sprintf("Deleted latest.txt on %s, was %s: no release has artifacts", res.Data.Remote, valueOr(res.Data.Current, "absent")))
			case res.Data.Written:
				PrintSuccess(cmd, fmt.Sprintf("latest.txt on %s: %s → %s", res.Data.Remote, valueOr(res.Data.Current, "absent"), res.Data.Latest))
			case update:
				fmt.Fprintf(out, "latest.txt on %s is correct: %s\n", res.Data.Remote, valueOr(res.Data.Current, "absent"))
			default:
				fmt.Fprintf(out, "latest.txt: %s\n", valueOr(res.Data.Current, "absent"))
				fmt.Fprintf(out, "records:    %s\n", valueOr(res.Data.Latest, "none"))
				switch {
				case res.Data.Unrecorded:
					fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: the cache has no release record of %s. Run gitsocial fetch, or create the record\n", res.Data.Current)
				case res.Data.Current != res.Data.Latest:
					fmt.Fprintln(cmd.ErrOrStderr(), "gitsocial: latest.txt and the records differ. Run gitsocial release artifacts latest --update")
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&remote, "remote", "", "Target remote, default the push remote")
	cmd.Flags().BoolVar(&update, "update", false, "Write the version of the records to latest.txt")
	return cmd
}

// valueOr returns a version, or the word for none when it is "".
func valueOr(version, none string) string {
	if version == "" {
		return none
	}
	return version
}
