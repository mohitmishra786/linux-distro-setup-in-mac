package cli

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/config"
	"github.com/mohitmishra786/distrolab/internal/project"
	"github.com/mohitmishra786/distrolab/internal/report"
	"github.com/mohitmishra786/distrolab/internal/runner"
)

// runFlags are the options of the commands that start containers.
type runFlags struct {
	on           []string
	arch         string
	jobs         int
	timeout      time.Duration
	memory       int64
	pids         int
	network      bool
	format       string
	strict       bool
	project      string
	lang         string
	compilerArgs []string

	verbose bool   // not for diff
	output  string // run only
	binary  string // diff only

	expected []string // from distrolab.toml
}

// engineFlags adds the options that every command with containers has.
func (f *runFlags) engineFlags(cmd *cobra.Command, timeout time.Duration, timeoutUse string) {
	fl := cmd.Flags()
	fl.StringSliceVar(&f.on, "on", nil, "distributions to use, separated by commas (default: see distrolab list)")
	fl.IntVar(&f.jobs, "jobs", 0, "distributions to run at once (default: from the engine's CPUs and memory)")
	fl.DurationVar(&f.timeout, "timeout", timeout, timeoutUse)
	fl.Int64Var(&f.memory, "memory", 2048, "memory limit for each container in MiB")
	fl.IntVar(&f.pids, "pids", 512, "limit on processes and threads in each container")
	fl.BoolVar(&f.network, "network", false, "allow network access")
	fl.StringVar(&f.format, "format", "text", "text, json, markdown or junit")
	fl.BoolVar(&f.strict, "strict", false, "fail when a distribution is not available, such as for lack of the toolchain")
}

// buildFlags adds the options for compiling files or running a command.
func (f *runFlags) buildFlags(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.arch, "arch", "native", "native, amd64 or arm64")
	fl.StringVar(&f.project, "project", "", "directory to copy into the containers")
	fl.StringVar(&f.lang, "lang", "", "toolchain for a command: c, c++, rust or go (default: from Cargo.toml or go.mod, else c)")
	fl.StringArrayVar(&f.compilerArgs, "compiler-arg", nil, "argument for the compiler, can be repeated")
}

func newRun() *cobra.Command {
	var f runFlags
	cmd := &cobra.Command{
		Use:   "run FILE... [-- PROGRAM-ARGUMENT...] | run -- COMMAND...",
		Short: "Build and run a program, or run a command, on each distribution",
		Long: `Compile the files and run the program on each distribution. The compiler follows
from the file type: C, C++, Rust or Go. With -- and no files before it, run a
command in a copy of the project instead. With no arguments at all, run what
distrolab.toml says.

The project is the directory around the files that has a distrolab.toml or is a
Git repository, or else the directory of the files. It is mounted read-only and
copied, so nothing in it changes. Programs run as an unprivileged user without
network access.`,
		Example: `  distrolab run hello.c
  distrolab run main.c util.c --compiler-arg=-Iinclude --compiler-arg=-lm
  distrolab run hello.c -- an-argument
  distrolab run --on alpine,fedora -- make test`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rep, err := f.execute(cmd, args, false)
			if err != nil {
				return err
			}
			return f.finish(cmd, rep, func(w io.Writer) error {
				if f.format == "markdown" {
					return rep.Markdown(w)
				}
				return rep.Text(w, f.verbose)
			})
		},
	}
	f.engineFlags(cmd, 2*time.Minute, "time limit for the build and again for the run")
	f.buildFlags(cmd)
	cmd.Flags().BoolVarP(&f.verbose, "verbose", "v", false, "show commands and the full output of every step")
	cmd.Flags().StringVar(&f.output, "output", "", "new directory for build products (what a command writes to /out)")
	return cmd
}

func newDiff() *cobra.Command {
	var f runFlags
	var all, failOnDifference bool
	cmd := &cobra.Command{
		Use:   "diff FILE... [-- PROGRAM-ARGUMENT...] | diff --binary PATH -- COMMAND...",
		Short: "Build everywhere and show what differs",
		Long: `Build and run like distrolab run, then compare the programs and what they did.
Only the properties that differ are printed.

To compare a program that a command builds, name it with --binary, relative to
the current directory. Without --binary only the compiler, the exit status and
the output of the command are compared.

Differences do not change the exit status unless --fail-on-difference is given.
Differences listed under expected_differences in distrolab.toml never do.`,
		Example: `  distrolab diff hello.c
  distrolab diff --all --format markdown hello.c
  distrolab diff --binary build/app -- make`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rep, err := f.execute(cmd, args, true)
			if err != nil {
				return err
			}
			rep.Properties = report.Compare(rep.Results, f.expected)
			if err := f.finish(cmd, rep, func(w io.Writer) error {
				if f.format == "markdown" {
					return rep.DiffMarkdown(w, all)
				}
				return rep.DiffText(w, all)
			}); err != nil {
				return err
			}
			if failOnDifference && report.Unexpected(rep.Properties) {
				return errFailed
			}
			return nil
		},
	}
	f.engineFlags(cmd, 2*time.Minute, "time limit for the build and again for the run")
	f.buildFlags(cmd)
	cmd.Flags().BoolVar(&all, "all", false, "print the properties that are equal too")
	cmd.Flags().BoolVar(&failOnDifference, "fail-on-difference", false, "exit with status 1 when a property differs that is not expected")
	cmd.Flags().StringVar(&f.binary, "binary", "", "program to compare after a command")
	return cmd
}

// execute does the work of run and diff up to the printing.
func (f *runFlags) execute(cmd *cobra.Command, args []string, inspect bool) (*report.Report, error) {
	target, err := f.target(cmd, args)
	if err != nil {
		return nil, err
	}
	if err := f.check(); err != nil {
		return nil, err
	}
	dists, err := selectDistributions(f.on)
	if err != nil {
		return nil, err
	}
	eng, err := detect(cmd)
	if err != nil {
		return nil, err
	}
	o := f.options(cmd, dists)
	o.Output, o.Inspect, o.Binary = f.output, inspect, f.binary
	results, err := runner.Run(cmd.Context(), eng, dists, target, o)
	if err != nil {
		return nil, err
	}
	return &report.Report{
		Schema:  report.Schema,
		Version: versionString(),
		Engine:  report.Engine{Name: eng.Name, Version: eng.Version, Arch: eng.Arch},
		Project: target.Root,
		Dir:     target.Dir,
		Files:   target.Files,
		Command: target.Command,
		Passed:  report.AllPassed(results, f.strict),
		Results: results,
	}, nil
}

func selectDistributions(names []string) ([]catalog.Distribution, error) {
	list, err := catalog.Load()
	if err != nil {
		return nil, internalError{err}
	}
	return list.Select(names)
}

// options turns the flags into the options of a run and warns about
// distributions that are out of support.
func (f *runFlags) options(cmd *cobra.Command, dists []catalog.Distribution) runner.Options {
	log := logger(cmd.ErrOrStderr())
	for _, d := range dists {
		if d.Expired(time.Now()) {
			log("%s: support ended on %s", d.Name, d.EndOfLife.Format(time.DateOnly))
		}
	}
	o := runner.Options{
		Jobs: f.jobs, Timeout: f.timeout, Memory: f.memory << 20, PIDs: f.pids,
		Network: f.network, Log: log,
	}
	if f.arch != "native" {
		o.Arch = f.arch
	}
	return o
}

// finish prints the report and turns its outcome into an exit status. human
// writes the formats that differ between commands.
func (f *runFlags) finish(cmd *cobra.Command, rep *report.Report, human func(io.Writer) error) error {
	var err error
	switch w := cmd.OutOrStdout(); f.format {
	case "json":
		err = rep.JSON(w)
	case "junit":
		err = rep.JUnit(w, f.strict)
	default:
		err = human(w)
	}
	if err != nil {
		return internalError{err}
	}
	if !rep.Passed {
		return errFailed
	}
	return nil
}

// target reads the positional arguments: files, then optionally -- and the
// program's arguments, or -- and a command. Without any, distrolab.toml decides.
func (f *runFlags) target(cmd *cobra.Command, args []string) (*project.Target, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, internalError{err}
	}
	c, err := config.Find(cwd)
	if err != nil {
		return nil, err
	}
	if err := f.apply(cmd, c); err != nil {
		return nil, err
	}
	from := project.Location{Project: f.project}
	files, rest := args, []string(nil)
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		files, rest = args[:dash], args[dash:]
	}
	if len(args) == 0 && len(c.Files)+len(c.Command) > 0 {
		from.Dir = c.Dir
		if len(c.Files) > 0 {
			files, rest = c.Files, c.ProgramArgs
		} else {
			rest = c.Command
		}
		if !cmd.Flags().Changed("compiler-arg") {
			f.compilerArgs = c.CompilerArgs
		}
		if !cmd.Flags().Changed("lang") {
			f.lang = c.Lang
		}
		if f.binary == "" {
			f.binary = c.Binary
		}
	}
	switch {
	case len(files) > 0 && f.lang != "":
		return nil, errors.New("--lang is for commands, the language of a file follows from its name")
	case len(files) > 0 && cmd.Flags().Changed("binary"):
		return nil, errors.New("--binary is for commands, a program built from files is compared without it")
	case len(files) > 0:
		return project.Files(from, files, f.compilerArgs, rest)
	case len(rest) == 0:
		return nil, errors.New("give a source file, or -- and a command, or set one in " + config.Name)
	case len(f.compilerArgs) > 0:
		return nil, errors.New("--compiler-arg needs a source file")
	}
	return project.Command(from, f.lang, rest)
}

// apply uses the settings of distrolab.toml for every option that is not given
// on the command line.
func (f *runFlags) apply(cmd *cobra.Command, c *config.Config) error {
	unset := func(name string) bool { return !cmd.Flags().Changed(name) }
	if len(c.On) > 0 && unset("on") {
		f.on = c.On
	}
	if c.Arch != "" && unset("arch") {
		f.arch = c.Arch
	}
	if c.Jobs != nil && unset("jobs") {
		f.jobs = *c.Jobs
	}
	if c.Timeout != nil && unset("timeout") {
		f.timeout = time.Duration(*c.Timeout)
	}
	if c.Memory != nil && unset("memory") {
		f.memory = *c.Memory
	}
	if c.PIDs != nil && unset("pids") {
		f.pids = *c.PIDs
	}
	if c.Network != nil && unset("network") {
		f.network = *c.Network
	}
	if c.Strict != nil && unset("strict") {
		f.strict = *c.Strict
	}
	if c.Project != "" && unset("project") {
		f.project = c.Project
		if !filepath.IsAbs(f.project) {
			f.project = filepath.Join(c.Dir, f.project)
		}
	}
	for _, name := range c.ExpectedDifferences {
		if !slices.Contains(report.PropertyNames(), name) {
			return fmt.Errorf("%s: unknown property %q under expected_differences (known: %s)",
				config.Name, name, strings.Join(report.PropertyNames(), ", "))
		}
	}
	f.expected = c.ExpectedDifferences
	return nil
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
	return checkFormat(f.format, "text", "json", "markdown", "junit")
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
