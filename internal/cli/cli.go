// Package cli is the command line of distrolab.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/engine"
	"github.com/mohitmishra786/distrolab/internal/report"
)

// Exit statuses. Scripts and the VS Code extension depend on them.
const (
	ExitPass        = 0
	ExitFail        = 1
	ExitUsage       = 2
	ExitEngine      = 3
	ExitInterrupted = 130
)

// version is set when a release is built.
var version = ""

func versionString() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}

// errFailed is returned when the command worked and the tested program did not.
var errFailed = errors.New("failed")

// internalError marks an error that is not the user's mistake.
type internalError struct{ error }

// Main runs the command line and returns the exit status.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(ctx)

	var unavailable *engine.UnavailableError
	var internal internalError
	switch {
	case err == nil:
		return ExitPass
	case ctx.Err() != nil:
		fmt.Fprintln(stderr, "distrolab: interrupted")
		return ExitInterrupted
	case errors.Is(err, errFailed):
		return ExitFail
	case errors.As(err, &unavailable):
		fmt.Fprintf(stderr, "distrolab: %v\n", err)
		return ExitEngine
	case errors.As(err, &internal):
		fmt.Fprintf(stderr, "distrolab: %v\n", err)
		return ExitFail
	}
	fmt.Fprintf(stderr, "distrolab: %v\nRun \"distrolab --help\" for usage.\n", err)
	return ExitUsage
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "distrolab",
		Short: "Build and run a program on several Linux distributions",
		Long: `DistroLab builds and runs a program on several Linux distributions, each in its
own container, and reports where it fails.

Exit status:
  0    every distribution that was tested passed
  1    at least one failed, or none could be tested. With --strict, also when
       one is not available
  2    the command line is wrong
  3    Docker or Podman is missing or does not respond
  130  interrupted, the containers were removed`,
		Version:       versionString(),
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE:          func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.PersistentFlags().String("engine", os.Getenv("DISTROLAB_ENGINE"),
		"container engine, docker or podman (default: the first that works, or $DISTROLAB_ENGINE)")
	root.AddCommand(newRun(), newDiff(), newCheck(), newList(), newDoctor(), newClean())
	return root
}

func detect(cmd *cobra.Command) (*engine.Engine, error) {
	name, err := cmd.Flags().GetString("engine")
	if err != nil {
		return nil, err
	}
	if name != "" && name != "docker" && name != "podman" {
		return nil, fmt.Errorf("unknown engine %q, use docker or podman", name)
	}
	return engine.Detect(cmd.Context(), name)
}

func checkFormat(format string, known ...string) error {
	if !slices.Contains(known, format) {
		return fmt.Errorf("unknown format %q, use one of %s", format, strings.Join(known, ", "))
	}
	return nil
}

// listEntry is one distribution in "distrolab list --format json".
type listEntry struct {
	Name          string   `json:"name"`
	Title         string   `json:"title"`
	Image         string   `json:"image"`
	Architectures []string `json:"architectures"`
	Default       bool     `json:"default"`
	EndOfLife     string   `json:"end_of_life"` // empty for a rolling release
	Expired       bool     `json:"expired"`
	Toolchains    []string `json:"toolchains"`
	Ready         []string `json:"ready"` // toolchains whose image is built for the native architecture
}

func newList() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Show the distributions, their architectures and which images are built",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			list, err := catalog.Load()
			if err != nil {
				return internalError{err}
			}
			// The list itself needs no engine, so print it even without one.
			eng, engineErr := detect(cmd)
			var unavailable *engine.UnavailableError
			if engineErr != nil && !errors.As(engineErr, &unavailable) {
				return engineErr
			}
			entries := []listEntry{}
			for _, d := range list.Distributions {
				entry := listEntry{
					Name: d.Name, Title: d.Title, Image: d.Reference(), Architectures: d.Architectures,
					Default: d.Default,
					Expired: d.Expired(time.Now()), Toolchains: []string{}, Ready: []string{},
				}
				if !d.Rolling {
					entry.EndOfLife = d.EndOfLife.Format(time.DateOnly)
				}
				for _, toolchain := range []string{"c", "rust", "go"} {
					if !d.Provides(toolchain) {
						continue
					}
					entry.Toolchains = append(entry.Toolchains, toolchain)
					if eng == nil {
						continue
					}
					built, err := eng.HasImage(cmd.Context(), d.LocalImage(toolchain, eng.Arch))
					if err != nil {
						return internalError{err}
					}
					if built {
						entry.Ready = append(entry.Ready, toolchain)
					}
				}
				entries = append(entries, entry)
			}
			if err := printList(cmd.OutOrStdout(), format, entries, eng != nil); err != nil {
				return internalError{err}
			}
			return engineErr
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "text or json")
	return cmd
}

func printList(w io.Writer, format string, entries []listEntry, engineWorks bool) error {
	if format == "json" {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"schema": report.Schema, "distributions": entries})
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tDISTRIBUTION\tARCHITECTURES\tDEFAULT\tSUPPORTED UNTIL\tIMAGES BUILT")
	for _, e := range entries {
		def, until, ready := "no", e.EndOfLife, strings.Join(e.Ready, ", ")
		if e.Default {
			def = "yes"
		}
		if e.Expired {
			until += " (ended)"
		}
		if until == "" {
			until = "rolling"
		}
		if !engineWorks {
			ready = "unknown"
		} else if ready == "" {
			ready = "none"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Name, e.Title, strings.Join(e.Architectures, ", "), def, until, ready)
	}
	return tw.Flush()
}

func newClean() *cobra.Command {
	return &cobra.Command{
		Use:   "clean",
		Short: "Remove DistroLab's images and containers",
		Long: `Remove every image and container that DistroLab created. This stops runs that are
still in progress. The distributions' own images and the engine's build cache are
left alone, because other projects may use them.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			eng, err := detect(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			containers, err := eng.Containers(ctx)
			if err != nil {
				return internalError{err}
			}
			if len(containers) > 0 {
				if err := eng.Remove(ctx, containers...); err != nil {
					return internalError{err}
				}
			}
			images, err := eng.Images(ctx)
			if err != nil {
				return internalError{err}
			}
			if len(images) > 0 {
				if err := eng.RemoveImages(ctx, images...); err != nil {
					return internalError{err}
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed %d containers and %d images.\n", len(containers), len(images))
			return nil
		},
	}
}
