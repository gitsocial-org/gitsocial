// main.go - CLI entry point, command registration, and TUI launcher
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui"
)

var version = "dev"

// resolveVersion falls back to the module version recorded by `go install`
// when the goreleaser ldflags stamp is absent.
func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return version
}

// startProfiling wires CPU/memory/trace profiling controlled by GITSOCIAL_PPROF.
// Modes: "cpu" (default file /tmp/gitsocial-cpu.pprof), "mem" (heap snapshot at
// exit -> /tmp/gitsocial-mem.pprof), "trace" (execution trace -> /tmp/gitsocial.trace).
// The returned stop function flushes the output; main calls it before the exit.
func startProfiling() func() {
	mode := os.Getenv("GITSOCIAL_PPROF")
	if mode == "" {
		return func() {}
	}
	switch mode {
	case "cpu":
		f, err := os.Create("/tmp/gitsocial-cpu.pprof")
		if err != nil {
			fmt.Fprintf(os.Stderr, "pprof: cannot create cpu profile: %v\n", err)
			return func() {}
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			fmt.Fprintf(os.Stderr, "pprof: cannot start cpu profile: %v\n", err)
			_ = f.Close()
			return func() {}
		}
		fmt.Fprintln(os.Stderr, "pprof: capturing CPU profile to /tmp/gitsocial-cpu.pprof")
		return func() {
			pprof.StopCPUProfile()
			_ = f.Close()
			fmt.Fprintln(os.Stderr, "pprof: wrote /tmp/gitsocial-cpu.pprof — analyze with: go tool pprof /tmp/gitsocial-cpu.pprof")
		}
	case "mem":
		fmt.Fprintln(os.Stderr, "pprof: will write heap snapshot to /tmp/gitsocial-mem.pprof on exit")
		return func() {
			f, err := os.Create("/tmp/gitsocial-mem.pprof")
			if err != nil {
				fmt.Fprintf(os.Stderr, "pprof: cannot create mem profile: %v\n", err)
				return
			}
			defer f.Close()
			runtime.GC()
			if err := pprof.WriteHeapProfile(f); err != nil {
				fmt.Fprintf(os.Stderr, "pprof: cannot write mem profile: %v\n", err)
				return
			}
			fmt.Fprintln(os.Stderr, "pprof: wrote /tmp/gitsocial-mem.pprof — analyze with: go tool pprof /tmp/gitsocial-mem.pprof")
		}
	case "trace":
		f, err := os.Create("/tmp/gitsocial.trace")
		if err != nil {
			fmt.Fprintf(os.Stderr, "pprof: cannot create trace: %v\n", err)
			return func() {}
		}
		if err := trace.Start(f); err != nil {
			fmt.Fprintf(os.Stderr, "pprof: cannot start trace: %v\n", err)
			_ = f.Close()
			return func() {}
		}
		fmt.Fprintln(os.Stderr, "pprof: capturing execution trace to /tmp/gitsocial.trace")
		return func() {
			trace.Stop()
			_ = f.Close()
			fmt.Fprintln(os.Stderr, "pprof: wrote /tmp/gitsocial.trace — analyze with: go tool trace /tmp/gitsocial.trace")
		}
	default:
		fmt.Fprintf(os.Stderr, "pprof: unknown GITSOCIAL_PPROF=%q (use cpu|mem|trace)\n", mode)
		return func() {}
	}
}

// main is the CLI entry point that registers commands and executes the root command.
func main() {
	stop := startProfiling()
	version = resolveVersion()
	cmd, err := buildRootCmd().ExecuteC()
	stop()

	printUnprintedError(os.Stdout, os.Stderr, os.Args[1:], cmd, err)
	os.Exit(exitCode(err))
}

// printUnprintedError prints an error of cobra itself, such as an unknown flag, with the usage on errOut, and with --json in the arguments the error as JSON on out; a command prints its own errors.
func printUnprintedError(out, errOut io.Writer, args []string, cmd *cobra.Command, err error) {
	var coded exitError
	if err == nil || errors.As(err, &coded) {
		return
	}
	text := protocol.TextWithoutUserInformation(err.Error())
	if jsonArgument(cmd, args) {
		data, _ := json.MarshalIndent(map[string]string{"error": text}, "", "  ") // a string map always marshals
		fmt.Fprintln(out, string(data))
	} else {
		fmt.Fprintln(errOut, cmd.ErrPrefix(), text)
	}
	fmt.Fprintln(errOut, cmd.UsageString())
}

// jsonArgument reports whether the arguments before a "--" set --json, read from the text because the parse of the flags failed; the value of a flag of cmd is skipped.
func jsonArgument(cmd *cobra.Command, args []string) bool {
	on, skip := false, false
	for _, arg := range args {
		if skip {
			skip = false
			continue
		}
		if arg == "--" {
			break
		}
		skip = takesValue(cmd, arg)
		if arg == "--json" {
			on = true
		} else if value, ok := strings.CutPrefix(arg, "--json="); ok {
			parsed, err := strconv.ParseBool(value)
			on = err == nil && parsed
		}
	}
	return on
}

// takesValue reports whether arg is a flag of cmd, with no "=", whose value is the next argument.
func takesValue(cmd *cobra.Command, arg string) bool {
	for _, flags := range []*pflag.FlagSet{cmd.Flags(), cmd.InheritedFlags()} {
		var flag *pflag.Flag
		if name, ok := strings.CutPrefix(arg, "--"); ok {
			flag = flags.Lookup(name)
		} else if len(arg) == 2 && arg[0] == '-' {
			flag = flags.ShorthandLookup(arg[1:])
		}
		if flag != nil {
			return flag.NoOptDefVal == ""
		}
	}
	return false
}

// buildRootCmd assembles the full command tree: root, core commands, and every
// registered extension.
func buildRootCmd() *cobra.Command {
	rootCmd := newRootCmd()

	// Core commands
	rootCmd.AddCommand(
		newStatusCmd(),
		newDoctorCmd(),
		newCloneCmd(),
		newFetchCmd(),
		newPushCmd(),
		newRemoteCmd(),
		NewExtConfigCmd(coreExt),
		newSettingsCmd(),
		newLogCmd(),
		newSearchCmd(),
		newShowCmd(),
		newRelatedCmd(),
		newExploreCmd(),
		newHistoryCmd(),
		newNotificationsCmd(),
		newTUICmd(),
		newDocsCmd(),
		newImportCmd(),
		newMirrorCmd(),
		newServeCmd(),
		newForkCmd(),
		newProposalCmd(),
		newIDCmd(),
		newPersonalCmd(),
		newGitRemoteS3Cmd(),
		newNotifyWaitCmd(),
	)

	// Extension commands (auto-registered via init())
	RegisterAllExtensions(rootCmd)

	return rootCmd
}

// newTUICmd creates the command for launching the interactive TUI.
func newTUICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "tui",
		Annotations: needs(needsRepository),
		Short:       "Launch interactive TUI for browsing posts",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			if err := tui.Run(cfg.WorkDir, cfg.CacheDir); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			return nil
		},
	}

	return cmd
}
