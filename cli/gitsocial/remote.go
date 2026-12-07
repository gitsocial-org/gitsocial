// remote.go - gitsocial remote: target-scoped operations — add (translating a
// pasted AWS S3 console URL to the s3:// identity and recording the s3 helper
// alias), default (the gitsocial.pushRemote defaults), and put (a plain
// bucket-object upload).
package main

import (
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// newRemoteCmd creates the `remote` command group.
func newRemoteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remote",
		Short: "Manage repository remotes",
	}
	cmd.AddCommand(newRemoteAddCmd())
	cmd.AddCommand(newRemoteDefaultCmd())
	cmd.AddCommand(newRemotePutCmd())
	return cmd
}

// newRemotePutCmd uploads a single local file as a plain object to an s3
// remote's bucket. It publishes foreign objects that live alongside the repo
// data but aren't part of the generated site (e.g. install.sh at the bucket
// root), which the release driver keeps current with each release. Site
// maintenance never deletes unrecognized root keys, so such objects are safe.
func newRemotePutCmd() *cobra.Command {
	var remote string
	var contentType string
	cmd := &cobra.Command{
		Use:         "put <key> <file>",
		Annotations: needs(needsRepository),
		Short:       "Upload one file to an s3 remote's bucket",
		Long: `Upload <file> to the s3 remote's bucket at <key> (under the remote's prefix)
as a plain object, overwriting any existing object at that key. Remote defaults
to the gitsocial push remote. Used by the release driver to publish foreign
objects such as install.sh at the bucket root. The Cache-Control header follows
the key's mutability, so a root key like install.sh is stored no-cache.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			key, file := args[0], args[1]
			if remote == "" {
				remote = git.PushRemote(cfg.WorkDir)
			}
			remoteURL := git.RemoteURL(cfg.WorkDir, remote)
			if remoteURL == "" {
				PrintError(cmd, fmt.Sprintf("remote %q is not configured", remote))
				return exit(ExitError)
			}
			if !strings.HasPrefix(remoteURL, "s3://") {
				PrintError(cmd, fmt.Sprintf("remote %q is %s, not an s3 remote", remote, protocol.WithoutUserInformation(remoteURL)))
				return exit(ExitError)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				PrintError(cmd, fmt.Sprintf("read %s: %v", file, err))
				return exit(ExitError)
			}
			if contentType == "" {
				contentType = mime.TypeByExtension(filepath.Ext(key))
			}
			if err := objstore.PutObjectToRemote(remoteURL, objstore.HelperEnvFromOS(), key, data, contentType); err != nil {
				PrintError(cmd, fmt.Sprintf("upload %s: %v", key, err))
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]any{"remote": remote, "key": key, "size": len(data)})
			}
			PrintSuccess(cmd, fmt.Sprintf("Uploaded %s (%d bytes) to %s", key, len(data), remote))
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "Target remote, default the push remote")
	cmd.Flags().StringVar(&contentType, "content-type", "", "Content-Type, default from the key's extension")
	return cmd
}

// newRemoteDefaultCmd sets or reports git config gitsocial.pushRemote, the
// remote(s) gitsocial push targets by default. The key is
// multi-valued: a bare `gitsocial push` fans out to every configured remote.
func newRemoteDefaultCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "default [name...]",
		Annotations: needs(needsRepository),
		Short:       "Set or show the default push remotes",
		Long: `Set the remote(s) gitsocial pushes to by default, stored in
git config gitsocial.pushRemote (multi-valued). With no argument, prints the
current resolution: the configured names, or "heuristic: <resolved>" when unset.
With several names, a bare ` + "`gitsocial push`" + ` fans out to each in order.

Examples:
  gitsocial remote default            # Show the current resolution
  gitsocial remote default backup     # Set "backup" as the default push remote
  gitsocial remote default r2 s3      # Push to both "r2" and "s3" by default`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)

			if len(args) == 0 {
				resolved, resolution := git.ResolvePushRemotes(cfg.WorkDir)
				if cfg.JSONOutput {
					return PrintJSON(cmd, map[string]any{"configured": git.ConfiguredPushRemotes(cfg.WorkDir), "resolved": resolved})
				}
				if resolution == git.PushConfigured {
					fmt.Fprintln(cmd.OutOrStdout(), strings.Join(resolved, " "))
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "heuristic: %s\n", strings.Join(resolved, " "))
				}
				return nil
			}

			for _, name := range args {
				if _, err := git.ExecGit(cfg.WorkDir, []string{"remote", "get-url", name}); err != nil {
					PrintError(cmd, fmt.Sprintf("remote %q does not exist", name))
					return exit(ExitError)
				}
			}
			if err := git.SetConfiguredPushRemotes(cfg.WorkDir, args); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			PrintSuccess(cmd, fmt.Sprintf("Default push remote(s) set to %q", strings.Join(args, " ")))
			return nil
		},
	}
}

// newRemoteAddCmd adds a remote, resolving s3:// and pasted AWS S3 console URLs
// to the s3:// identity and recording the helper alias so plain git works.
func newRemoteAddCmd() *cobra.Command {
	var makeDefault bool
	var enableSite bool
	cmd := &cobra.Command{
		Use:         "add [name] <url>",
		Annotations: needs(needsRepository),
		Short:       "Add a git or s3 remote",
		Long: `Add a git remote. An s3:// URL or a pasted AWS S3 console URL is
normalized to s3://<endpoint-host>/<bucket>/<prefix> and the s3 helper
alias is recorded, so plain git works there too. The name defaults to
origin. The accepted URL shapes are in documentation/S3.md.

--default appends the remote to git config gitsocial.pushRemote.
--site sets site.publish in the core config, so a push to an s3 remote
also rebuilds the browser static site.

Examples:
  gitsocial remote add s3://s3.us-east-1.amazonaws.com/my-bucket/repo
  gitsocial remote add https://us-east-1.console.aws.amazon.com/s3/buckets/my-bucket
  gitsocial remote add upstream s3://<endpoint-host>/<bucket>/repo
  gitsocial remote add s3 s3://<endpoint-host>/<bucket>/repo --default --site`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			name, rawURL := "origin", args[0]
			if len(args) == 2 {
				name, rawURL = args[0], args[1]
			}
			remoteURL := rawURL
			identity, isS3, err := protocol.ResolveS3URL(rawURL)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if isS3 {
				remoteURL = identity
			}
			if _, err := git.ExecGit(cfg.WorkDir, []string{"remote", "add", name, remoteURL}); err != nil {
				PrintError(cmd, fmt.Sprintf("add remote %q: %v", name, err))
				return exit(ExitError)
			}
			if isS3 {
				if err := ensureLocalS3Alias(cfg.WorkDir); err != nil {
					PrintError(cmd, err.Error())
					return exit(ExitError)
				}
			}
			// With --json the steps give one document at the end, and a failed step prints each done step on stderr before its error.
			var done []string
			step := func(message string) {
				done = append(done, protocol.TextWithoutUserInformation(message))
				if !cfg.JSONOutput {
					PrintSuccess(cmd, message)
				}
			}
			printFailure := func(err error) {
				if cfg.JSONOutput {
					for _, line := range done {
						fmt.Fprintln(cmd.ErrOrStderr(), "gitsocial: "+line)
					}
				}
				PrintError(cmd, err.Error())
			}
			step(fmt.Sprintf("Added remote %q → %s", name, protocol.WithoutUserInformation(remoteURL)))
			added := map[string]any{"status": "success", "message": done[0]}
			if makeDefault {
				if err := git.AppendConfiguredPushRemote(cfg.WorkDir, name); err != nil {
					printFailure(err)
					return exit(ExitError)
				}
				added["default"] = git.ConfiguredPushRemotes(cfg.WorkDir)
				step(fmt.Sprintf("Default push remote(s): %s", strings.Join(git.ConfiguredPushRemotes(cfg.WorkDir), " ")))
			}
			if enableSite {
				if _, err := site.SetWorkspaceSiteValue(cfg.Workspace, "publish", "true"); err != nil {
					printFailure(err)
					return exit(ExitError)
				}
				added["site"] = true
				step("Site rebuild enabled (site.publish = true)")
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, added)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&makeDefault, "default", false, "Append the remote to the default push targets")
	cmd.Flags().BoolVar(&enableSite, "site", false, "Set site.publish so a push rebuilds the site")
	return cmd
}
