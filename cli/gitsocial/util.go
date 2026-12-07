// util.go - CLI utilities for config, output formatting, and exit codes
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

const (
	ExitSuccess     = 0
	ExitError       = 1
	ExitInvalidArgs = 2
	ExitNotRepo     = 5
)

// exitError carries the exit code a command asks the process to end with.
type exitError struct{ code int }

// Error names the exit code the command asked for.
func (e exitError) Error() string { return fmt.Sprintf("exit code %d", e.code) }

// exit returns the error a command returns to exit with the given code.
func exit(code int) error { return exitError{code: code} }

// exitCode reports the process exit code for a command error; an error of cobra itself, such as an unknown flag, is exit 2.
func exitCode(err error) int {
	if err == nil {
		return ExitSuccess
	}
	var coded exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	return ExitInvalidArgs
}

// failError prints an error that a command returns by PrintError and returns exit 1; an exit error passes as it is.
func failError(cmd *cobra.Command, err error) error {
	var coded exitError
	if err == nil || errors.As(err, &coded) {
		return err
	}
	PrintError(cmd, err.Error())
	return exit(ExitError)
}

type Config struct {
	WorkDir    string
	CacheDir   string
	JSONOutput bool
	Workspace  gitmsg.Workspace // the value of the command, read one time by the root hook
}

type ctxKey struct{}

// WithConfig stores config in context for command handlers.
func WithConfig(ctx context.Context, cfg *Config) context.Context {
	return context.WithValue(ctx, ctxKey{}, cfg)
}

// GetConfig retrieves config from the command context.
func GetConfig(cmd *cobra.Command) *Config {
	if cmd.Context() == nil {
		return nil
	}
	cfg, ok := cmd.Context().Value(ctxKey{}).(*Config)
	if !ok {
		return nil
	}
	return cfg
}

// EnsureGitRepo verifies the working directory is a git repository.
func EnsureGitRepo(cmd *cobra.Command) bool {
	cfg := GetConfig(cmd)
	if cfg == nil || !cfg.Workspace.Repository {
		PrintError(cmd, "not a git repository")
		return false
	}
	return true
}

// The annotation of a runnable command that names what it needs before it runs.
const (
	needsKey        = "needs"
	needsNothing    = "nothing"
	needsRepository = "repository"
	needsItems      = "items"
)

// needs returns the annotations of a command that needs nothing, a repository, or the items of the workspace in the cache.
func needs(value string) map[string]string {
	return map[string]string{needsKey: value}
}

// requireNeed runs the check of the need that a command declares; the root hook calls it before each command.
func requireNeed(cmd *cobra.Command) error {
	switch cmd.Annotations[needsKey] {
	case needsRepository:
		if !EnsureGitRepo(cmd) {
			return exit(ExitNotRepo)
		}
	case needsItems:
		return requireItems(cmd)
	}
	return nil
}

// requireItems refuses a directory that is no repository, then syncs the workspace into the cache; a failed sync is a debug line, and the command reads the cache as it is.
func requireItems(cmd *cobra.Command) error {
	if !EnsureGitRepo(cmd) {
		return exit(ExitNotRepo)
	}
	if _, err := client.SyncWorkspaceLocal(GetConfig(cmd).Workspace); err != nil {
		slog.Debug("sync workspace", "error", err)
	}
	return nil
}

// PrintJSON writes the value as indented JSON to the command's stdout.
func PrintJSON(cmd *cobra.Command, v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		PrintError(cmd, "marshal JSON")
		return exit(ExitError)
	}
	fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return nil
}

// noteLines prints a note that is no result: on stdout in the text form, and with --json on stderr with the gitsocial: prefix on its first line, so that stdout holds one JSON document.
func noteLines(cmd *cobra.Command, lines ...string) {
	out := cmd.OutOrStdout()
	if cfg := GetConfig(cmd); cfg != nil && cfg.JSONOutput && len(lines) > 0 {
		out, lines = cmd.ErrOrStderr(), append([]string{"gitsocial: " + lines[0]}, lines[1:]...)
	}
	for _, line := range lines {
		fmt.Fprintln(out, line)
	}
}

// PrintError outputs an error message in text or JSON format, each URL in it with no user information.
func PrintError(cmd *cobra.Command, msg string) {
	msg = protocol.TextWithoutUserInformation(msg)
	cfg := GetConfig(cmd)
	if cfg != nil && cfg.JSONOutput {
		_ = PrintJSON(cmd, map[string]string{"error": msg}) // a string map always marshals
	} else {
		fmt.Fprintf(cmd.ErrOrStderr(), "error: %s\n", msg)
	}
}

// PrintCredentialsNotStored prints one line on stderr when a writer removed the user information of an address.
func PrintCredentialsNotStored(cmd *cobra.Command, removed bool) {
	if removed {
		fmt.Fprintln(cmd.ErrOrStderr(), protocol.CredentialsNotStored)
	}
}

// PrintSuccess outputs a success message in text or JSON format, each URL in it with no user information.
func PrintSuccess(cmd *cobra.Command, msg string) {
	msg = protocol.TextWithoutUserInformation(msg)
	cfg := GetConfig(cmd)
	if cfg != nil && cfg.JSONOutput {
		_ = PrintJSON(cmd, map[string]string{"status": "success", "message": msg}) // a string map always marshals
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s\n", msg)
	}
}

// OpenInEditor writes initial to a temp file, opens it in the user's editor,
// reads back the saved content, and strips lines beginning with `#` (treated
// as instructional comments, git-commit style). The suffix (e.g. ".md") is
// applied so editors apply the right syntax highlighting. Editor lookup
// order: GITSOCIAL_EDITOR, EDITOR, VISUAL, then `vi`.
//
// Returns an error if the editor exits non-zero. Returns "" with no error
// when the saved content is empty or only comments (caller decides whether
// that aborts the command — git commit treats it as abort; memo create
// treats it as "subject-only memo").
func OpenInEditor(initial, suffix string) (string, error) {
	f, err := os.CreateTemp("", "gitsocial-edit-*"+suffix)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := f.Name()
	defer os.Remove(tmpPath)

	if initial != "" {
		if _, err := f.WriteString(initial); err != nil {
			f.Close()
			return "", fmt.Errorf("write template: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close temp file: %w", err)
	}

	editor := os.Getenv("GITSOCIAL_EDITOR")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}
	if editor == "" {
		editor = "vi"
	}

	// Run editor with passthrough stdio so the user sees the editor UI.
	cmd := exec.Command("sh", "-c", editor+" "+tmpPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("run editor %q: %w", editor, err)
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("read edited content: %w", err)
	}
	return stripCommentLines(string(raw)), nil
}

// stripCommentLines removes lines starting with `#` (after leading whitespace)
// from the editor's saved content, mirroring git's commit-message convention.
// Trailing/leading whitespace is also trimmed so an editor save that left a
// single trailing newline doesn't count as content.
func stripCommentLines(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// IsInteractive reports whether the process is running attached to a terminal
// on stdin and stdout. Used by commands that want to open $EDITOR only when
// the user is at a TTY (scripts and piped invocations should skip the editor).
func IsInteractive() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

// ResolveDisplayIdentity returns the author name, email, and timestamp to
// display, preferring imported-content origin over the git author: the origin
// author replaces the git author and the origin time replaces the timestamp
// when parseable. Mirrors the TUI's origin-aware detail cards.
func ResolveDisplayIdentity(name, email string, ts time.Time, origin *protocol.Origin) (string, string, time.Time) {
	if origin == nil {
		return name, email, ts
	}
	if a := protocol.OriginDisplayAuthor(origin); a != "" {
		name = a
		email = origin.AuthorEmail
	}
	if origin.Time != "" {
		if t, err := time.Parse(time.RFC3339, origin.Time); err == nil {
			ts = t
		}
	}
	return name, email, ts
}

// ExitCode gives the exit code of a library error code: INVALID_ARGUMENT is 2, each other code is 1.
func ExitCode(code string) int {
	if code == "INVALID_ARGUMENT" {
		return ExitInvalidArgs
	}
	return ExitError
}

// failResult prints the error of a failed library result and returns the exit of its code.
func failResult(cmd *cobra.Command, e *result.Error) error {
	PrintError(cmd, e.Text())
	return exit(ExitCode(e.Code))
}

// enumFlag gives the value of a flag in the form of its set: an empty value is the flag not given, and the British spelling of canceled is canceled; another value outside the set is exit 2 with a text that names the set.
func enumFlag(cmd *cobra.Command, name, value string, allowed ...string) (string, error) {
	if value == "cancelled" && slices.Contains(allowed, "canceled") { //nolint:misspell // the British spelling that a state flag takes
		value = "canceled"
	}
	if !cmd.Flags().Changed(name) || value == "" || slices.Contains(allowed, value) {
		return value, nil
	}
	return value, refuseFlag(cmd, name, value, allowed...)
}

// refuseFlag prints that the value of a flag is outside its set, with the set, and returns exit 2.
func refuseFlag(cmd *cobra.Command, name, value string, allowed ...string) error {
	set := allowed[len(allowed)-1]
	if len(allowed) > 1 {
		set = strings.Join(allowed[:len(allowed)-1], ", ") + " or " + set
	}
	PrintError(cmd, fmt.Sprintf("invalid --%s %q: use %s", name, value, set))
	return exit(ExitInvalidArgs)
}

// editStateFlag gives the value of the --state flag of an edit in the form of its set; an explicit empty value is refused, because an edit has no state to clear.
func editStateFlag(cmd *cobra.Command, value string, allowed ...string) (string, error) {
	if cmd.Flags().Changed("state") && value == "" {
		return value, refuseFlag(cmd, "state", value, allowed...)
	}
	return enumFlag(cmd, "state", value, allowed...)
}

// dateFlag reads the value of a date flag in the form YYYY-MM-DD; another value is exit 2.
func dateFlag(cmd *cobra.Command, name, value string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		PrintError(cmd, fmt.Sprintf("invalid --%s %q: use YYYY-MM-DD", name, value))
		return time.Time{}, exit(ExitInvalidArgs)
	}
	return t, nil
}

// readStdin reads all of the input as lines with no final newline and no carriage return at a line end.
func readStdin(in io.Reader) (string, error) {
	data, err := io.ReadAll(in)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return strings.Join(lines, "\n"), nil
}

// readStdinSubjectBody reads all of the input and splits it at the first blank line into a subject and a body, each trimmed.
func readStdinSubjectBody(in io.Reader) (string, string, error) {
	content, err := readStdin(in)
	if err != nil {
		return "", "", err
	}
	subject, body, _ := strings.Cut(content, "\n\n")
	return strings.TrimSpace(subject), strings.TrimSpace(body), nil
}
