// config.go - CLI commands for managing extension configuration
package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

const coreExt = "core"

// NewExtConfigCmd creates a config command with get/set/list subcommands for the given extension.
func NewExtConfigCmd(ext string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: fmt.Sprintf("Manage %s extension configuration", ext),
	}
	cmd.AddCommand(
		newExtConfigGetCmd(ext),
		newExtConfigSetCmd(ext),
		newExtConfigListCmd(ext),
	)
	// The core config carries the static-site customization (title/accent/
	// favicon) under a `site` sub-object; expose it as `config site ...`.
	// Per-endpoint S3 credentials live beside it as `config credentials ...`.
	if ext == coreExt {
		cmd.AddCommand(newSiteConfigCmd())
		cmd.AddCommand(newCredentialsConfigCmd())
	}
	return cmd
}

// newExtConfigGetCmd builds the command that prints one extension config value.
func newExtConfigGetCmd(ext string) *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Get a config value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			key := args[0]
			value, ok := gitmsg.GetExtConfigValue(cfg.WorkDir, ext, key)
			if !ok {
				PrintError(cmd, fmt.Sprintf("key not found: %s", key))
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"key": key, "value": value})
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), value)
			}
			return nil
		},
	}
}

// newExtConfigSetCmd builds the command that sets one extension config value.
func newExtConfigSetCmd(ext string) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a config value",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			key := args[0]
			value := args[1]
			if err := gitmsg.SetExtConfigValue(cfg.WorkDir, ext, key, value); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"key": key, "value": value})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("%s = %s", key, value))
			}
			return nil
		},
	}
}

// newExtConfigListCmd builds the command that lists an extension's config values.
func newExtConfigListCmd(ext string) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all config values",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			items := gitmsg.ListExtConfig(cfg.WorkDir, ext)
			if cfg.JSONOutput {
				return PrintJSON(cmd, items)
			} else {
				if len(items) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "No config set")
					return nil
				}
				for _, item := range items {
					fmt.Fprintf(cmd.OutOrStdout(), "%s = %s\n", item.Key, item.Value)
				}
			}
			return nil
		},
	}
}

// effectiveSiteConfig returns the site config that a push to the remote publishes, the workspace values for no remote; a config that cannot be read gives none and a warn line.
func effectiveSiteConfig(cfg *Config, remote string) site.SiteCustomization {
	c, err := site.EffectiveSiteCustomization(cfg.Workspace, objstore.ReadSiteOverride(cfg.Workspace.Dir, remote))
	if err != nil {
		log.Warn("read site config", "error", err)
	}
	return c
}

// newSiteConfigCmd creates the `config site` group for the static-site
// customization stored under the `site` sub-object of refs/gitmsg/core/config.
func newSiteConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "site",
		Short: "Manage static site customization",
		Long: `Set the browser site's title, accent color, favicon and the other site
keys. Values live in the site object of the core config ref and reach the
bucket as .gitsocial/site/site-config.json on the next push.

Keys:
  title         plain text for the tab title and the header
  description   plain text, up to 300 characters
  accent        accent color, #rgb or #rrggbb
  accentDark    accent color for dark mode, same form
  favicon       a bucket key relative to the site root, or an https:// URL
  image         og:image for every page: a bucket key or an https:// URL
  url           the public base URL, absolute https://, trailing slash
  publish       true or false, default false: the site master switch
  pages         true or false, default false: the crawlable HTML pages
  forkPullRequests  true or false, default false: the open pull requests of forks
  objectStore   true or false, default true: the app keeps git objects in the browser
  filesInclude  comma-separated globs the file pages also publish
  filesExclude  comma-separated globs the file pages skip

Validation is in documentation/STATIC-SITE.md.`,
	}
	cmd.AddCommand(newSiteConfigGetCmd(), newSiteConfigSetCmd(), newSiteConfigListCmd())
	return cmd
}

// configReadable prints the error of an extension config that cannot be read, for a command that writes the config, and reports whether the read worked.
func configReadable(cmd *cobra.Command, workdir, ext string) bool {
	if _, err := gitmsg.ReadExtConfig(workdir, ext); err != nil {
		PrintError(cmd, err.Error())
		return false
	}
	return true
}

// newSiteConfigGetCmd builds the command that prints one site customization value.
func newSiteConfigGetCmd() *cobra.Command {
	var remote string
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Get a site customization value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			key := args[0]
			val := site.SiteValue(effectiveSiteConfig(cfg, remote), key)
			if val == "" {
				PrintError(cmd, fmt.Sprintf("key not found: %s", key))
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"key": key, "value": val})
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), val)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "Show the effective value for this remote")
	return cmd
}

// newSiteConfigListCmd builds the command that lists site customization values.
func newSiteConfigListCmd() *cobra.Command {
	var remote string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List site customization values",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			c := effectiveSiteConfig(cfg, remote)
			if cfg.JSONOutput {
				return PrintJSON(cmd, c)
			}
			if c == (site.SiteCustomization{}) {
				fmt.Fprintln(cmd.OutOrStdout(), "No site customization set")
				return nil
			}
			for _, k := range site.SiteKeys() {
				if v := site.SiteValue(c, k); v != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "%s = %s\n", k, v)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "Show the effective values for this remote")
	return cmd
}

// newSiteConfigSetCmd builds the command that sets a site customization value.
func newSiteConfigSetCmd() *cobra.Command {
	var remote string
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a site customization value",
		Long: `Set a site customization value. Valid keys: title, description, accent,
accentDark, favicon, image, url, publish, pages, forkPullRequests,
objectStore, filesInclude, filesExclude.

  accent, accentDark  #rgb or #rrggbb, such as #0a7 or #00dddd
  favicon             a bucket key relative to the site root, uploaded
                      with gitsocial remote put, or an https:// URL
  image               a bucket key relative to the site root, uploaded
                      with gitsocial remote put, or an https:// URL
  url                 absolute https://, http:// for localhost only, no
                      query or fragment, normalized to a trailing slash
  description         plain text, 300 characters max
  publish, pages      true or false, both default false; pages needs
                      publish true and a valid url
  forkPullRequests    true or false, default false: publish the open
                      pull requests of registered forks
  objectStore         true or false, default true: the app keeps the git
                      objects it read in the browser's Cache API

Without --remote, an empty value removes the key. With --remote <name>
the value is stored in git config as remote.<name>.gitsocial-site-<key>
and applies only to pushes to that remote. Only url, publish and pages
are overridable per remote.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			key, value := args[0], args[1]
			var resolved, label string
			var err error
			if remote != "" {
				resolved, err = site.SetRemoteSiteOverride(cfg.Workspace, remote, key, value)
				label = fmt.Sprintf("remote %q: ", remote)
			} else {
				resolved, err = site.SetWorkspaceSiteValue(cfg.Workspace, key, value)
			}
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				out := map[string]string{"key": key, "value": resolved}
				if remote != "" {
					out["remote"] = remote
				}
				return PrintJSON(cmd, out)
			}
			PrintSuccess(cmd, fmt.Sprintf("%s%s = %s", label, key, resolved))
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "Store the value per remote in git config")
	return cmd
}
