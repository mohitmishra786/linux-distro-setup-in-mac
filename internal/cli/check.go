package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohitmishra786/distrolab/internal/config"
	"github.com/mohitmishra786/distrolab/internal/elfinfo"
	"github.com/mohitmishra786/distrolab/internal/loader"
	"github.com/mohitmishra786/distrolab/internal/report"
	"github.com/mohitmishra786/distrolab/internal/runner"
)

func newCheck() *cobra.Command {
	var f runFlags
	cmd := &cobra.Command{
		Use:   "check PROGRAM [-- ARGUMENT...]",
		Short: "Show on which distributions an existing Linux program starts",
		Long: `Compare the libraries and symbol versions that a program needs with what each
distribution has, then start it there. Where it does not start, the result names
the missing loader, library, version or symbol.

The plain image of each distribution is used. A library that a package would add
counts as missing.

Without arguments the program is started with --version, and any exit status
counts as started. With arguments of your own it has to exit with status 0.`,
		Example: `  distrolab check ./mybinary
  distrolab check ./mybinary -- --self-test`,
		RunE: func(cmd *cobra.Command, args []string) error { return check(cmd, args, &f) },
	}
	f.engineFlags(cmd, 10*time.Second, "time limit for the program")
	cmd.Flags().BoolVarP(&f.verbose, "verbose", "v", false, "show the output of the program")
	return cmd
}

func check(cmd *cobra.Command, args []string, f *runFlags) error {
	files, rest := args, []string(nil)
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		files, rest = args[:dash], args[dash:]
	}
	if len(files) != 1 {
		return errors.New("give one program")
	}
	program, info, err := readProgram(files[0])
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		program.Args = rest
	}

	cwd, err := os.Getwd()
	if err != nil {
		return internalError{err}
	}
	c, err := config.Find(cwd)
	if err != nil {
		return err
	}
	// The project's architecture and its time limit are for builds.
	c.Arch, c.Timeout = "", nil
	f.arch = "native"
	if err := f.apply(cmd, c); err != nil {
		return err
	}
	if err := f.check(); err != nil {
		return err
	}
	dists, err := selectDistributions(f.on)
	if err != nil {
		return err
	}
	eng, err := detect(cmd)
	if err != nil {
		return err
	}
	results, err := runner.Check(cmd.Context(), eng, dists, program, f.options(cmd, dists))
	if err != nil {
		return err
	}
	rep := &report.Report{
		Schema:  report.Schema,
		Version: versionString(),
		Engine:  report.Engine{Name: eng.Name, Version: eng.Version, Arch: eng.Arch},
		Files:   []string{program.Name},
		Passed:  report.AllPassed(results, f.strict),
		Results: results,
		Binary:  info,
	}
	return f.finish(cmd, rep, func(w io.Writer) error {
		if f.format == "markdown" {
			return rep.CheckMarkdown(w)
		}
		return rep.CheckText(w, f.verbose)
	})
}

// readProgram reads the file on the host and rejects what cannot be started on
// Linux.
func readProgram(name string) (*runner.Program, *elfinfo.Info, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		return nil, nil, err
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return nil, nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	info, err := elfinfo.Read(file)
	if err != nil {
		return nil, nil, fmt.Errorf("%s is not a Linux program: %w", name, err)
	}
	if info.Type == "shared library" || info.Type == "object file" {
		return nil, nil, fmt.Errorf("%s cannot be started, it is a %s", name, info.Type)
	}
	if info.Arch != "amd64" && info.Arch != "arm64" {
		return nil, nil, fmt.Errorf("%s is for %s, only amd64 and arm64 are supported", name, info.Arch)
	}
	needs, err := loader.Read(file)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	return &runner.Program{File: path, Name: filepath.Base(path), Arch: info.Arch, Needs: needs}, info, nil
}
