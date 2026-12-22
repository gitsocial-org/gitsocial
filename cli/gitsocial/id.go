// id.go - The id command group and its commands verify and resolve
package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// newIDCmd creates the top-level id command.
func newIDCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "id",
		Short: "Verify and resolve commit identities",
	}
	cmd.AddCommand(
		newIDVerifyCmd(),
		newIDResolveCmd(),
		newIDEntryCmd(),
	)
	return cmd
}

// newIDVerifyCmd builds the command that verifies a commit signature.
func newIDVerifyCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "verify <commit>",
		Annotations: needs(needsRepository),
		Short:       "Verify a commit signature",
		Long: `Verify a commit's signature against the forge's attestations and, when
identity.dns_verification is on and no forge attests it, the domain file of
the author email, which it asks at once. A commit that the key of a forge
signed prints "Signed by <host> with its own key, not by a key of the
author". The trust model is in documentation/IDENTITY.md.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)

			hash, signerKey, err := goodSignerKey(cfg.WorkDir, cfg.Workspace.RepoURL, args[0])
			signedBy := ""
			if err == nil {
				signedBy, err = identity.ForgeSignedHost(signerKey)
			}
			if err != nil {
				if cfg.JSONOutput {
					if err := PrintJSON(cmd, map[string]any{"verified": false, "error": err.Error()}); err != nil {
						return err
					}
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "Unverified: %s\n", err.Error())
				}
				return exit(ExitError)
			}
			email, _ := git.CommitAuthorEmail(cfg.WorkDir, hash) // a commit that git cannot read failed at its hash
			repoURL := cfg.Workspace.RepoURL
			signerFormat := "gpg"
			if strings.HasPrefix(signerKey, "SHA256:") {
				signerFormat = "ssh"
			}
			signerKey = identity.NormalizeSignerKey(signerKey)
			if signedBy != "" {
				if cfg.JSONOutput {
					return PrintJSON(cmd, map[string]any{"verified": false, "signer_format": signerFormat, "signer_key": signerKey, "email": email, "signed_by": signedBy})
				}
				fmt.Fprintln(cmd.OutOrStdout(), identity.ForgeSignedStatement(signedBy))
				return nil
			}

			binding, vErr := identity.VerifyNow(signerKey, email, protocol.CommitKey{RepoURL: repoURL, Hash: hash})
			if vErr == nil && (binding == nil || !binding.Verified) && !identity.IsDNSVerificationEnabled() {
				fmt.Fprintln(cmd.ErrOrStderr(), "The domain source is off, so the domain of the email was not asked. To turn it on, run: gitsocial settings set identity.dns_verification true")
			}
			if cfg.JSONOutput {
				out := map[string]any{
					"verified":      binding != nil && binding.Verified,
					"signer_format": signerFormat,
					"signer_key":    signerKey,
					"email":         email,
				}
				if binding != nil {
					out["source"] = string(binding.Source)
					if binding.ForgeHost != "" {
						out["forge_host"] = binding.ForgeHost
					}
					if binding.ForgeAccount != "" {
						out["forge_account"] = binding.ForgeAccount
					}
				}
				if vErr != nil {
					out["error"] = vErr.Error()
				}
				if err := PrintJSON(cmd, out); err != nil || vErr == nil {
					return err
				}
				return exit(ExitError)
			}
			if binding != nil && binding.Verified {
				fmt.Fprintf(cmd.OutOrStdout(), "Verified: %s (%s, source: %s", email, signerFormat, binding.Source)
				if binding.ForgeHost != "" {
					fmt.Fprintf(cmd.OutOrStdout(), ", host: %s", binding.ForgeHost)
				}
				fmt.Fprintln(cmd.OutOrStdout(), ")")
				return nil
			}
			if vErr != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Unverified: %s\n", vErr.Error())
				return exit(ExitError)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Unverified")
			return nil
		},
	}
}

// goodSignerKey returns the full hash of the commit that rev names and the key of its signature, from git or from a key block of the forge, and an error when the signature has no key.
func goodSignerKey(workdir string, repoURL protocol.RepoID, rev string) (string, string, error) {
	hash, err := git.CommitHash(workdir, rev)
	if err != nil {
		return "", "", fmt.Errorf("read commit %s: %w", rev, err)
	}
	key, keyID, err := identity.SignerKeyNow(workdir, repoURL, hash)
	if err != nil {
		return "", "", err
	}
	if key == "" && keyID != "" {
		return "", "", fmt.Errorf("commit %s: the key %s is not in the keyring, and the forge gave no key", hash, keyID)
	}
	if key == "" {
		return "", "", fmt.Errorf("commit %s has no good signature", hash)
	}
	return hash, key, nil
}

// newIDResolveCmd builds the command that resolves an identity over DNS.
func newIDResolveCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "resolve <email>",
		Annotations: needs(needsNothing),
		Short:       "Resolve an identity over DNS",
		Long: `Resolve an email address to its identity through the DNS well-known
endpoint of its domain.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			email := args[0]

			resolved, err := identity.ResolveIdentity(email)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, resolved)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Email:    %s\n", resolved.Email)
				fmt.Fprintf(cmd.OutOrStdout(), "Key:      %s\n", resolved.Key)
				fmt.Fprintf(cmd.OutOrStdout(), "Type:     %s\n", resolved.KeyType())
				if resolved.Repo != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "Repo:     %s\n", resolved.Repo)
				}
			}
			return nil
		},
	}
}

// FormatAuthorWithVerification returns "Name <badge> <email>" with the email that a mark of identity.VerifiedItem covers, else "Name <email>", with no badge from the name.
func FormatAuthorWithVerification(name, email, markEmail string) string {
	name = text.WithoutBadge(name)
	if markEmail != "" {
		return fmt.Sprintf("%s %s <%s>", name, text.Badge, markEmail)
	}
	return fmt.Sprintf("%s <%s>", name, email)
}
