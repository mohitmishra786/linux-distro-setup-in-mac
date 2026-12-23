package runner

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/engine"
	"github.com/mohitmishra786/distrolab/internal/loader"
	"github.com/mohitmishra786/distrolab/internal/report"
)

// Program is an existing Linux program to start on each distribution.
type Program struct {
	File string   // absolute path on the host
	Name string   // file name in the container
	Arch string   // amd64 or arm64
	Args []string // nil tries --version

	Needs *loader.Object
}

// Check starts an existing program in the plain image of each distribution. The
// result says exactly what is missing where it does not start.
func Check(ctx context.Context, e *engine.Engine, dists []catalog.Distribution, p *Program, o Options) ([]report.Result, error) {
	o.Arch = p.Arch
	return each(ctx, e, dists, o, func(ctx context.Context, j *job) report.Result { return j.check(ctx, p) })
}

func (j *job) check(ctx context.Context, p *Program) report.Result {
	r := j.result()
	stop, ok := j.prepare(ctx, &r, catalog.NoToolchain, p.File, "/src/"+p.Name)
	defer stop()
	if !ok {
		return r
	}
	finish := func(s report.Status, reason string) report.Result {
		r.Status, r.Reason = s, reason
		return r
	}
	program := "/work/" + p.Name
	if s, err := j.stepAs(ctx, "root", "/", setupTime, []string{"chmod", "755", program}); err != nil || s.ExitCode != 0 {
		return finish(report.Error, "could not make the copy executable")
	}

	missing, err := j.missing(ctx, p)
	if err != nil {
		return finish(report.Error, fmt.Sprintf("could not compare the libraries: %v", err))
	}
	r.Missing = missing

	args := p.Args
	if args == nil {
		args = []string{"--version"}
	}
	r.Run, err = j.stepAs(ctx, catalog.User, "/work", j.Timeout, append([]string{program}, args...))
	status, reason := j.judge(ctx, "the program", r.Run, err)
	return finish(startResult(status, reason, r.Run, missing, p.Args == nil))
}

// loaderErrors are the messages of glibc's and musl's loaders, and of the
// engine when the kernel refuses the file or its loader does not exist.
var loaderErrors = regexp.MustCompile(`error while loading shared libraries|` +
	"version `.*' not found \\(required by|symbol lookup error|" +
	`Error loading shared library|Error relocating|` +
	`(?i:exec.*(no such file or directory|exec format error))`)

// startResult decides whether the program started. The run has the last word:
// the comparison only explains why a program did not start. probing means that
// the user gave no arguments and --version was a guess.
func startResult(status report.Status, reason string, s *report.Step, missing []loader.Missing, probing bool) (report.Status, string) {
	if status == report.Error {
		return status, reason
	}
	var lacks []string
	for _, m := range missing {
		lacks = append(lacks, m.String())
	}
	if s.ExitCode != 0 && status == report.Fail && loaderErrors.MatchString(s.Stderr+s.Stdout) {
		if len(lacks) == 0 {
			lacks = []string{strings.TrimSpace(s.Stderr + s.Stdout)}
		}
		return report.Fail, "will not start: " + strings.Join(lacks, "; ")
	}
	note := "started"
	switch {
	case s.Signal != "":
		return report.Fail, "started, then " + reason
	case probing && status == report.Timeout:
		note = "started, and was still running at the time limit"
	case probing && status == report.Fail:
		note = fmt.Sprintf("started, exit status %d for --version", s.ExitCode)
	case status != report.Pass:
		return status, "started, but " + reason
	}
	if len(lacks) > 0 {
		note += ", but " + strings.Join(lacks, "; ")
	}
	return report.Pass, note
}

// missing compares the program with the files in the container.
func (j *job) missing(ctx context.Context, p *Program) ([]loader.Missing, error) {
	dirs := loader.Directories(j.Arch)
	// Only what every shell has built in: plain images lack find.
	const list = `for d in "$@"; do for f in "$d"/*.so*; do [ -e "$f" ] && echo "$f"; done; done; true`
	s, err := j.stepAs(ctx, "root", "/", setupTime, append([]string{"sh", "-c", list, "sh"}, dirs...))
	if err != nil {
		return nil, err
	}
	if s.ExitCode != 0 {
		return nil, fmt.Errorf("%s", strings.TrimSpace(s.Stderr))
	}
	return loader.Check(p.Needs, &containerFiles{ctx: ctx, job: j, files: strings.Split(s.Stdout, "\n")}, dirs)
}

type containerFiles struct {
	ctx   context.Context
	job   *job
	files []string
}

func (c *containerFiles) Exists(path string) bool { return slices.Contains(c.files, path) }

func (c *containerFiles) Open(path string) (*loader.Object, error) {
	tmp, err := os.CreateTemp("", "distrolab-lib-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := c.job.readFile(c.ctx, path, tmp); err != nil {
		return nil, err
	}
	return loader.Read(tmp)
}
