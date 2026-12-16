// credentials.go - gitsocial config credentials: per-endpoint S3 key pairs in
// ~/.config/gitsocial/credentials.json, so a multi-remote push can sign each
// provider with its own keys.
package main

import (
	"bufio"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// newCredentialsConfigCmd creates the `config credentials` group managing the
// per-endpoint-host S3 credentials file.
func newCredentialsConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "credentials",
		Short: "Manage S3 credentials per endpoint host",
		Long: `Manage S3 credentials, stored per endpoint host in
~/.config/gitsocial/credentials.json with mode 0600, so one push can
authenticate to several providers. XDG_CONFIG_HOME moves the file.

Resolution when a request to a bucket is signed:
  1. GITSOCIAL_S3_ACCESS_KEY and GITSOCIAL_S3_SECRET_KEY
  2. the credentials.json entry for the remote's endpoint host
  3. AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY

Credentials are keyed by endpoint host, the granularity providers scope
keys to:
  <account>.r2.cloudflarestorage.com
  s3.us-east-1.amazonaws.com
  127.0.0.1:9000`,
	}
	cmd.AddCommand(newCredentialsSetCmd(), newCredentialsListCmd(), newCredentialsRemoveCmd())
	return cmd
}

// resolveCredentialHost maps a remote name, s3:// URL, or bare endpoint host to
// the credentials-file key (the endpoint host of an s3 push URL, else of the fetch URL).
func resolveCredentialHost(workdir, arg string) (string, error) {
	target := arg
	if pushURL := git.PushURL(workdir, arg); strings.HasPrefix(pushURL, "s3://") {
		target = pushURL
	} else if url := git.RemoteURL(workdir, arg); url != "" {
		target = url
	}
	if strings.HasPrefix(target, "s3://") {
		host, _, _, err := objstore.ParseS3URL(target)
		if err != nil {
			return "", fmt.Errorf("resolve endpoint host: %w", err)
		}
		return host, nil
	}
	if target != arg {
		return "", fmt.Errorf("remote %q is %s, not an s3 remote", arg, target)
	}
	host := strings.ToLower(strings.TrimSpace(arg))
	if host == "" || strings.ContainsAny(host, "/ ") {
		return "", fmt.Errorf("not a remote name or endpoint host: %q", arg)
	}
	return host, nil
}

// maskKey shortens a key for listing: first 4 chars plus an ellipsis.
func maskKey(key string) string {
	if len(key) <= 4 {
		return key
	}
	return key[:4] + "…"
}

// newCredentialsSetCmd builds the command that stores a key pair for a host.
func newCredentialsSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "set <remote-or-host>",
		Annotations: needs(needsNothing),
		Short:       "Store a key pair for an endpoint host",
		Long: `Store an S3 key pair for a remote, resolved to its endpoint host, or for
a bare endpoint host. A remote name needs a repository; an endpoint host
works in any directory. Reads two lines from stdin, the access key then the
secret key, so it works interactively and piped:

  gitsocial config credentials set r2
  printf '%s\n%s\n' "$ACCESS" "$SECRET" | gitsocial config credentials set r2

The file is written with 0600 permissions.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			host, err := resolveCredentialHost(cfg.WorkDir, args[0])
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			// Prompts go to stderr so piped stdin and --json stdout stay clean.
			reader := bufio.NewReader(cmd.InOrStdin())
			readLine := func(prompt string) string {
				fmt.Fprint(cmd.ErrOrStderr(), prompt)
				line, err := reader.ReadString('\n')
				if err != nil && line == "" {
					return ""
				}
				return strings.TrimSpace(line)
			}
			access := readLine("Access key: ")
			secret := readLine("Secret key: ")
			if access == "" || secret == "" {
				PrintError(cmd, "expected the access key and the secret key as two stdin lines")
				return exit(ExitError)
			}
			creds, err := objstore.ReadCredentialsFile()
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			creds[host] = objstore.Credential{AccessKey: access, SecretKey: secret}
			if err := objstore.WriteCredentialsFile(creds); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"host": host, "accessKey": maskKey(access)})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Stored credentials for %s (%s)", host, maskKey(access)))
			}
			return nil
		},
	}
}

// newCredentialsListCmd builds the command that lists stored credential hosts.
func newCredentialsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "list",
		Annotations: needs(needsNothing),
		Short:       "List stored credential hosts",
		Long: `List the endpoint hosts with stored credentials. Access keys print
masked, and secret keys do not print.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			creds, err := objstore.ReadCredentialsFile()
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			hosts := make([]string, 0, len(creds))
			for host := range creds {
				hosts = append(hosts, host)
			}
			sort.Strings(hosts)
			if cfg.JSONOutput {
				masked := make(map[string]string, len(creds))
				for _, host := range hosts {
					masked[host] = maskKey(creds[host].AccessKey)
				}
				return PrintJSON(cmd, masked)
			}
			if len(hosts) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No credentials stored")
				return nil
			}
			for _, host := range hosts {
				fmt.Fprintf(cmd.OutOrStdout(), "%s = %s\n", host, maskKey(creds[host].AccessKey))
			}
			return nil
		},
	}
}

// newCredentialsRemoveCmd builds the command that removes a host's credentials.
func newCredentialsRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "remove <remote-or-host>",
		Annotations: needs(needsNothing),
		Short:       "Remove the credentials for an endpoint host",
		Long: `Remove the S3 key pair of a remote, resolved to its endpoint host, or of
a bare endpoint host, the key that set stores.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			host, err := resolveCredentialHost(cfg.WorkDir, args[0])
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			creds, err := objstore.ReadCredentialsFile()
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if _, ok := creds[host]; !ok {
				PrintError(cmd, fmt.Sprintf("no credentials stored for %s", host))
				return exit(ExitError)
			}
			delete(creds, host)
			if err := objstore.WriteCredentialsFile(creds); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"removed": host})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Removed credentials for %s", host))
			}
			return nil
		},
	}
}
