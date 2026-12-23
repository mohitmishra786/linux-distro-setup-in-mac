// Package runner carries out a run: one container per distribution, side by
// side, each removed when its work is done.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/elfinfo"
	"github.com/mohitmishra786/distrolab/internal/engine"
	"github.com/mohitmishra786/distrolab/internal/project"
	"github.com/mohitmishra786/distrolab/internal/report"
)

// Options are the choices that apply to every distribution in a run.
type Options struct {
	Arch    string // amd64 or arm64, empty for what the engine runs natively
	Jobs    int    // 0 chooses from the engine's CPUs and memory
	Timeout time.Duration
	Memory  int64 // bytes per container
	PIDs    int
	Network bool
	Output  string // host directory for build products, empty to discard them
	Inspect bool   // read the ELF file afterwards
	Binary  string // the ELF file a command leaves, relative to its directory
	Log     func(format string, args ...any)
}

// outputLimit is how much of each output stream is kept.
const outputLimit = 1 << 20

// setupTime bounds copying the project in and asking for the compiler's version.
// The user's time limit is about their program, so it does not cover these.
const setupTime = 2 * time.Minute

// cleanupTime bounds the calls that must finish after an interrupt.
const cleanupTime = 60 * time.Second

// Jobs is the default number of distributions to run at once. Each needs a CPU,
// and all their memory limits together should fit in the engine's memory.
func Jobs(cpus int, engineMemory, containerMemory int64) int {
	return max(1, min(cpus, int(engineMemory/containerMemory)))
}

// Run tests the target on each distribution. The results are in the order of
// dists. The error is set when the run was interrupted or the engine stopped
// answering, not when a distribution failed.
func Run(ctx context.Context, e *engine.Engine, dists []catalog.Distribution, target *project.Target, o Options) ([]report.Result, error) {
	return each(ctx, e, dists, o, func(ctx context.Context, j *job) report.Result { return j.run(ctx, target) })
}

// each calls work for every distribution, as many at once as the options allow.
func each(ctx context.Context, e *engine.Engine, dists []catalog.Distribution, o Options, work func(context.Context, *job) report.Result) ([]report.Result, error) {
	id := make([]byte, 4)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	if o.Arch == "" {
		o.Arch = e.Arch
	}
	if o.Jobs == 0 {
		o.Jobs = Jobs(e.CPUs, e.Memory, o.Memory)
	}
	results := make([]report.Result, len(dists))
	var unsure atomic.Bool // a container may still be there
	slots := make(chan struct{}, o.Jobs)
	var wg sync.WaitGroup
	for i, d := range dists {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			j := job{engine: e, dist: d, Options: o, runID: hex.EncodeToString(id), unsure: &unsure}
			results[i] = work(ctx, &j)
			if ctx.Err() == nil {
				o.Log("%s: %s", d.Name, results[i].Status)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return results, ctx.Err()
	}
	failed := func(r report.Result) bool { return r.Status == report.Error }
	if unsure.Load() || slices.ContainsFunc(results, failed) {
		// One distribution can fail for its own reasons. Tell that apart from
		// an engine that has gone away.
		if err := e.Ping(ctx); err != nil {
			return results, &engine.UnavailableError{Reason: fmt.Sprintf("%s stopped responding: %v", e.Name, err)}
		}
	}
	return results, nil
}

type job struct {
	Options
	engine    *engine.Engine
	dist      catalog.Distribution
	target    *project.Target
	runID     string
	container string
	unsure    *atomic.Bool
}

// result starts the result for the job's distribution.
func (j *job) result() report.Result {
	return report.Result{
		Distribution: j.dist.Name,
		Title:        j.dist.Title,
		Image:        j.dist.Reference(),
		Arch:         j.Arch,
		Emulated:     j.Arch != j.engine.Arch,
	}
}

// prepare builds the image if it is missing, starts the container and copies
// source, which is mounted at mountPoint, to /work. When it returns false, the
// result says why. The returned function removes the container.
func (j *job) prepare(ctx context.Context, r *report.Result, toolchain, source, mountPoint string) (stop func(), ok bool) {
	stop = func() {}
	fail := func(s report.Status, format string, args ...any) (func(), bool) {
		r.Status, r.Reason = s, fmt.Sprintf(format, args...)
		return stop, false
	}
	if ctx.Err() != nil {
		return fail(report.Error, "interrupted")
	}
	if toolchain != catalog.NoToolchain && len(j.dist.Toolchains[toolchain]) == 0 {
		return fail(report.Unavailable, "no %s toolchain for this distribution", toolchain)
	}
	if !j.dist.Supports(j.Arch) {
		return fail(report.Unavailable, "the image exists only for %s", strings.Join(j.dist.Architectures, " and "))
	}
	image := j.dist.LocalImage(toolchain, j.Arch)
	if err := j.ensureImage(ctx, image, toolchain); err != nil {
		var build *engine.BuildError
		if errors.As(err, &build) && strings.Contains(build.Log, "exec format error") {
			return fail(report.Error, "%s cannot run %s images here, emulation is not set up", j.engine.Name, j.Arch)
		}
		return fail(report.Error, "could not build the image: %v", err)
	}
	stop, err := j.start(ctx, image, source, mountPoint)
	if err != nil {
		return fail(report.Error, "could not start the container: %v", err)
	}
	if err := j.copyIn(ctx); err != nil {
		return fail(report.Error, "could not copy the project: %v", err)
	}
	return stop, true
}

func (j *job) run(ctx context.Context, target *project.Target) report.Result {
	j.target = target
	r := j.result()
	stop, ok := j.prepare(ctx, &r, target.Language.Toolchain, target.Root, "/src")
	defer stop()
	if !ok {
		return r
	}
	finish := func(s report.Status, format string, args ...any) report.Result {
		r.Status, r.Reason = s, fmt.Sprintf(format, args...)
		return r
	}
	var err error
	if version, err := j.step(ctx, setupTime, j.target.Language.VersionCommand()); err == nil {
		r.Compiler, _, _ = strings.Cut(version.Stdout, "\n")
	}

	command := j.target.Command
	if len(j.target.Files) > 0 {
		program := "/out/" + j.target.Output
		r.Build, err = j.step(ctx, j.Timeout, j.target.CompileCommand(program))
		if status, reason := j.judge(ctx, "the build", r.Build, err); status != report.Pass {
			return finish(status, "%s", reason)
		}
		command = append([]string{program}, j.target.ProgramArgs...)
	}
	r.Run, err = j.step(ctx, j.Timeout, command)
	status, reason := j.judge(ctx, "the program", r.Run, err)

	if j.Output != "" && (status == report.Pass || status == report.Fail) {
		dir := filepath.Join(j.Output, j.dist.Name+"-"+j.Arch)
		if err := j.copyOut(ctx, dir); err != nil {
			return finish(report.Error, "could not copy the build products: %v", err)
		}
		r.Output = dir
	}
	if j.Inspect {
		r.Documentation = j.dist.CompilerDefaults
		info, err := j.inspect(ctx)
		if err != nil && status == report.Pass {
			return finish(report.Fail, "%v", err)
		}
		r.ELF = info
	}
	return finish(status, "%s", reason)
}

// inspect reads the program's ELF file. A command without --binary has none.
func (j *job) inspect(ctx context.Context) (*elfinfo.Info, error) {
	file := "/out/" + j.target.Output
	if len(j.target.Files) == 0 {
		if j.Binary == "" {
			return nil, nil
		}
		file = path.Join("/work", j.target.Dir, j.Binary)
	}
	tmp, err := os.CreateTemp("", "distrolab-elf-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := j.readFile(ctx, file, tmp); err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", file, err)
	}
	info, err := elfinfo.Read(tmp)
	if err != nil {
		return nil, fmt.Errorf("%s is not a readable ELF file: %w", file, err)
	}
	return info, nil
}

// readFile copies a file out of the container. It follows symbolic links, which
// the engines' cp commands treat in different ways.
func (j *job) readFile(ctx context.Context, file string, to io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, setupTime)
	defer cancel()
	var stderr limitedBuffer
	status, err := j.engine.Exec(ctx, j.container, "root", "/", to, &stderr, "cat", file)
	if err != nil {
		return err
	}
	if status != 0 {
		return errors.New(strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (j *job) ensureImage(ctx context.Context, image, toolchain string) error {
	found, err := j.engine.HasImage(ctx, image)
	if err != nil || found {
		return err
	}
	j.Log("%s: building the %s image for %s, once", j.dist.Name, toolchain, j.Arch)
	begin := time.Now()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	done := make(chan error, 1)
	go func() { done <- j.engine.Build(ctx, image, j.Arch, j.dist.Containerfile(toolchain)) }()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			j.Log("%s: still building the image, %s so far", j.dist.Name, time.Since(begin).Round(time.Second))
		}
	}
}

// start creates the container. The returned function removes it and is safe to
// call when start failed.
//
// Neither call can be interrupted. Otherwise an interrupt while the engine is
// creating the container could leave one behind.
func (j *job) start(ctx context.Context, image, source, mountPoint string) (stop func(), err error) {
	return j.startNamed(ctx, fmt.Sprintf("distrolab-%s-%s", j.runID, j.dist.Name), image, source, mountPoint)
}

func (j *job) startNamed(ctx context.Context, name, image, source, mountPoint string) (stop func(), err error) {
	j.container = name
	stop = func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
		defer cancel()
		err := j.engine.Remove(ctx, j.container)
		if err == nil {
			return
		}
		if running, inspectErr := j.engine.Running(ctx, j.container); running || inspectErr != nil {
			if j.unsure != nil {
				j.unsure.Store(true)
			}
			j.Log("%s: could not remove container %s: %v", j.dist.Name, j.container, err)
		}
	}
	startCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
	defer cancel()
	err = j.engine.Start(startCtx, engine.ContainerOptions{
		Name:    j.container,
		RunID:   j.runID,
		Image:   image,
		Arch:    j.Arch,
		Source:  source,
		Target:  mountPoint,
		Memory:  fmt.Sprint(j.Memory),
		PIDs:    j.PIDs,
		Network: j.Network,
		// The copy, the version, the build and the run, and time for the
		// engine's own work.
		Lifetime: 2*setupTime + 2*j.Timeout + 2*time.Minute,
	})
	return stop, err
}

// copyIn copies the project to /work and gives it to the unprivileged user.
func (j *job) copyIn(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, setupTime)
	defer cancel()
	owner := catalog.User + ":" + catalog.User
	for _, command := range [][]string{
		{"cp", "-a", "/src/.", "/work/"},
		{"chown", "-R", "-h", owner, "/work"},
	} {
		var stderr limitedBuffer
		status, err := j.engine.Exec(ctx, j.container, "root", "/", &stderr, &stderr, command...)
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("it took longer than %s", setupTime)
		}
		if err != nil {
			return err
		}
		if status != 0 {
			return errors.New(strings.TrimSpace(stderr.String()))
		}
	}
	return nil
}

// step runs one command as the unprivileged user in the project copy.
func (j *job) step(ctx context.Context, limit time.Duration, command []string) (*report.Step, error) {
	return j.stepAs(ctx, catalog.User, path.Join("/work", j.target.Dir), limit, command)
}

// stepAs runs one command as user in dir.
func (j *job) stepAs(ctx context.Context, user, dir string, limit time.Duration, command []string) (*report.Step, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var stdout, stderr limitedBuffer
	begin := time.Now()
	status, err := j.engine.Exec(ctx, j.container, user, dir, &stdout, &stderr, command...)
	return &report.Step{
		Command:   command,
		ExitCode:  status,
		Signal:    report.SignalName(status),
		Duration:  time.Since(begin).Seconds(),
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Truncated: stdout.truncated || stderr.truncated,
	}, err
}

// judge turns the end of a step into a status and a reason.
func (j *job) judge(ctx context.Context, what string, s *report.Step, err error) (report.Status, string) {
	switch {
	case ctx.Err() != nil:
		return report.Error, "interrupted"
	case errors.Is(err, context.DeadlineExceeded):
		return report.Timeout, fmt.Sprintf("%s did not finish within %s", what, j.Timeout)
	case err != nil:
		return report.Error, err.Error()
	case s.ExitCode == 0:
		return report.Pass, ""
	}
	if running, err := j.engine.Running(ctx, j.container); !running || err != nil {
		return report.Error, "the container stopped unexpectedly"
	}
	switch {
	case s.Signal == "SIGKILL" && j.outOfMemory(ctx):
		return report.Fail, fmt.Sprintf("%s used more than the memory limit of %d MiB", what, j.Memory>>20)
	case s.Signal != "":
		return report.Fail, fmt.Sprintf("%s was ended by %s (exit status %d)", what, s.Signal, s.ExitCode)
	}
	return report.Fail, fmt.Sprintf("%s ended with exit status %d", what, s.ExitCode)
}

// outOfMemory asks the container's control group whether the kernel killed a
// process for lack of memory.
func (j *job) outOfMemory(ctx context.Context) bool {
	s, err := j.stepAs(ctx, "root", "/", setupTime, []string{"cat", "/sys/fs/cgroup/memory.events"})
	if err != nil {
		return false
	}
	for line := range strings.Lines(s.Stdout) {
		if count, ok := strings.CutPrefix(strings.TrimSpace(line), "oom_kill "); ok {
			return count != "0"
		}
	}
	return false
}

func (j *job) copyOut(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return j.engine.CopyOut(ctx, j.container, "/out", dir)
}

// limitedBuffer keeps the first outputLimit bytes and drops the rest, so that a
// program that never stops printing cannot fill the host's memory.
type limitedBuffer struct {
	strings.Builder
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	keep := p
	if room := outputLimit - b.Len(); len(p) > room {
		keep, b.truncated = p[:room], true
	}
	b.Builder.Write(keep)
	return len(p), nil
}
