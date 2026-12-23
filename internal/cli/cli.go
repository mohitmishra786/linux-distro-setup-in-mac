// Package cli is the command line of distrolab.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/engine"
	"github.com/mohitmishra786/distrolab/internal/project"
	"github.com/mohitmishra786/distrolab/internal/report"
	"github.com/mohitmishra786/distrolab/internal/runner"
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

// failed is returned when the command worked and the tested program did not.
var failed = errors.New("failed")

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
	case errors.Is(err, failed):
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
	root.AddCommand(newRun(), newList(), newClean())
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

func checkFormat(format string) error {
	if format != "text" && format != "json" {
		return fmt.Errorf("unknown format %q, use text or json", format)
	}
	return nil
}

type runFlags struct {
	on           []string
	arch         string
	jobs         int
	timeout      time.Duration
	memory       int64
	pids         int
	network      bool
	format       string
	verbose      bool
	strict       bool
	project      string
	output       string
	lang         string
	compilerArgs []string
}

func newRun() *cobra.Command {
	var f runFlags
	cmd := &cobra.Command{
		Use:   "run FILE... [-- PROGRAM-ARGUMENT...] | run -- COMMAND...",
		Short: "Build and run a program, or run a command, on each distribution",
		Long: `Compile the files and run the program on each distribution. The compiler follows
from the file type: C, C++, Rust or Go. With -- and no files before it, run a
command in a copy of the project instead.

The project is the Git repository around the files, or their directory when there
is none. It is mounted read-only and copied, so nothing in it changes. Programs
run as an unprivileged user without network access.`,
		Example: `  distrolab run hello.c
  distrolab run main.c util.c --compiler-arg=-Iinclude --compiler-arg=-lm
  distrolab run hello.c -- an-argument
  distrolab run --on alpine,fedora -- make test`,
		RunE: func(cmd *cobra.Command, args []string) error { return run(cmd, args, &f) },
	}
	fl := cmd.Flags()
	fl.StringSliceVar(&f.on, "on", nil, "distributions to use, separated by commas (default: see distrolab list)")
	fl.StringVar(&f.arch, "arch", "native", "native, amd64 or arm64")
	fl.IntVar(&f.jobs, "jobs", 0, "distributions to run at once (default: from the engine's CPUs and memory)")
	fl.DurationVar(&f.timeout, "timeout", 2*time.Minute, "time limit for the build and again for the run")
	fl.Int64Var(&f.memory, "memory", 2048, "memory limit for each container in MiB")
	fl.IntVar(&f.pids, "pids", 512, "limit on processes and threads in each container")
	fl.BoolVar(&f.network, "network", false, "allow network access")
	fl.StringVar(&f.format, "format", "text", "text or json")
	fl.BoolVarP(&f.verbose, "verbose", "v", false, "show commands and the full output of every step")
	fl.BoolVar(&f.strict, "strict", false, "fail when a distribution is not available, such as for lack of the toolchain")
	fl.StringVar(&f.project, "project", "", "directory to copy into the containers")
	fl.StringVar(&f.output, "output", "", "new directory for build products (what a command writes to /out)")
	fl.StringVar(&f.lang, "lang", "", "toolchain for a command: c, c++, rust or go (default: from Cargo.toml or go.mod, else c)")
	fl.StringArrayVar(&f.compilerArgs, "compiler-arg", nil, "argument for the compiler, can be repeated")
	return cmd
}

func run(cmd *cobra.Command, args []string, f *runFlags) error {
	target, err := f.target(cmd, args)
	if err != nil {
		return err
	}
	if err := f.check(); err != nil {
		return err
	}
	list, err := catalog.Load()
	if err != nil {
		return internalError{err}
	}
	dists, err := list.Select(f.on)
	if err != nil {
		return err
	}
	eng, err := detect(cmd)
	if err != nil {
		return err
	}

	log := logger(cmd.ErrOrStderr())
	for _, d := range dists {
		if d.Expired(time.Now()) {
			log("%s: support ended on %s", d.Name, d.EndOfLife.Format(time.DateOnly))
		}
	}
	o := runner.Options{
		Jobs: f.jobs, Timeout: f.timeout, Memory: f.memory << 20, PIDs: f.pids,
		Network: f.network, Output: f.output, Log: log,
	}
	if f.arch != "native" {
		o.Arch = f.arch
	}
	results, err := runner.Run(cmd.Context(), eng, dists, target, o)
	if err != nil {
		return err
	}
	rep := &report.Report{
		Schema:  report.Schema,
		Version: versionString(),
		Engine:  report.Engine{Name: eng.Name, Version: eng.Version, Arch: eng.Arch},
		Project: target.Root,
		Files:   target.Files,
		Command: target.Command,
		Passed:  report.AllPassed(results, f.strict),
		Results: results,
	}
	if f.format == "json" {
		err = rep.JSON(cmd.OutOrStdout())
	} else {
		err = rep.Text(cmd.OutOrStdout(), f.verbose)
	}
	if err != nil {
		return internalError{err}
	}
	if !rep.Passed {
		return failed
	}
	return nil
}

// target reads the positional arguments: files, then optionally -- and the
// program's arguments, or -- and a command.
func (f *runFlags) target(cmd *cobra.Command, args []string) (*project.Target, error) {
	files, rest := args, []string(nil)
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		files, rest = args[:dash], args[dash:]
	}
	switch {
	case len(files) > 0 && f.lang != "":
		return nil, errors.New("--lang is for commands, the language of a file follows from its name")
	case len(files) > 0:
		return project.Files(f.project, files, f.compilerArgs, rest)
	case len(rest) == 0:
		return nil, errors.New("give a source file, or -- and a command")
	case len(f.compilerArgs) > 0:
		return nil, errors.New("--compiler-arg needs a source file")
	}
	return project.Command(f.project, f.lang, rest)
}

// check validates the flags that need no engine.
func (f *runFlags) check() error {
	switch {
	case f.arch != "native" && f.arch != "amd64" && f.arch != "arm64":
		return fmt.Errorf("unknown architecture %q, use native, amd64 or arm64", f.arch)
	case f.jobs < 0:
		return errors.New("--jobs cannot be negative")
	case f.timeout < time.Second:
		return errors.New("--timeout must be at least 1s")
	case f.memory < 64 || f.memory > math.MaxInt64>>20:
		return errors.New("--memory must be at least 64, in MiB")
	case f.pids < 16:
		return errors.New("--pids must be at least 16")
	}
	if f.output != "" {
		entries, err := os.ReadDir(f.output)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("--output: %s already has files in it", f.output)
		}
	}
	return checkFormat(f.format)
}

// logger writes progress lines from several goroutines.
func logger(w io.Writer) func(string, ...any) {
	var mu sync.Mutex
	return func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, format+"\n", args...)
	}
}

// listEntry is one distribution in "distrolab list --format json".
type listEntry struct {
	Name          string   `json:"name"`
	Title         string   `json:"title"`
	Image         string   `json:"image"`
	Architectures []string `json:"architectures"`
	Default       bool     `json:"default"`
	EndOfLife     string   `json:"end_of_life"`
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
			if err := checkFormat(format); err != nil {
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
					Default: d.Default, EndOfLife: d.EndOfLife.Format(time.DateOnly),
					Expired: d.Expired(time.Now()), Toolchains: []string{}, Ready: []string{},
				}
				for _, toolchain := range []string{"c", "rust", "go"} {
					if len(d.Toolchains[toolchain]) == 0 {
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
