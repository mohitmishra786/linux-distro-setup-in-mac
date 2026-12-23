// Package report defines the result of a run and prints it.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mohitmishra786/distrolab/internal/elfinfo"
	"github.com/mohitmishra786/distrolab/internal/loader"
)

// Schema is the version of the JSON format. It goes up when a field changes its
// meaning or is removed.
const Schema = 1

// Status is the outcome on one distribution.
type Status string

const (
	Pass        Status = "pass"
	Fail        Status = "fail"          // the build or the program failed
	Timeout     Status = "timeout"       // a step ran longer than allowed
	Unavailable Status = "not available" // no toolchain or no image for the architecture
	Error       Status = "error"         // DistroLab could not carry out the test
)

// Step is one command that ran in a container.
type Step struct {
	Command   []string `json:"command"`
	ExitCode  int      `json:"exit_code"`
	Signal    string   `json:"signal,omitempty"`
	Duration  float64  `json:"duration_seconds"`
	Stdout    string   `json:"stdout"`
	Stderr    string   `json:"stderr"`
	Truncated bool     `json:"truncated"` // output beyond the limit was dropped
}

// Result is the outcome on one distribution.
type Result struct {
	Distribution string `json:"distribution"`
	Title        string `json:"title"`
	Image        string `json:"image"`
	Arch         string `json:"arch"`
	Emulated     bool   `json:"emulated"`
	Status       Status `json:"status"`
	Reason       string `json:"reason,omitempty"`
	Compiler     string `json:"compiler,omitempty"`
	Build        *Step  `json:"build,omitempty"`
	Run          *Step  `json:"run,omitempty"`
	Output       string `json:"output_directory,omitempty"`

	ELF           *elfinfo.Info `json:"elf,omitempty"` // the program, when it was compared
	Documentation string        `json:"compiler_documentation,omitempty"`

	Missing []loader.Missing `json:"missing,omitempty"` // what an existing program lacks here
}

// Engine names the container engine that was used.
type Engine struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Arch    string `json:"arch"`
}

// Report is a whole run.
type Report struct {
	Schema  int      `json:"schema"`
	Version string   `json:"distrolab_version"`
	Engine  Engine   `json:"engine"`
	Project string   `json:"project"`
	Dir     string   `json:"directory"` // relative to project, "./main.c" in an error message starts here
	Files   []string `json:"files,omitempty"`
	Command []string `json:"command,omitempty"`
	Passed  bool     `json:"passed"`
	Results []Result `json:"results"`

	Properties []Property    `json:"properties,omitempty"` // set by a comparison
	Binary     *elfinfo.Info `json:"binary,omitempty"`     // the existing program that was checked
}

// AllPassed reports whether the run counts as a success: something passed and
// nothing failed. A distribution without the toolchain does not fail the run
// unless strict is set, but a run in which no distribution was tested is not a
// success.
func AllPassed(results []Result, strict bool) bool {
	passed := false
	for _, r := range results {
		switch r.Status {
		case Pass:
			passed = true
		case Unavailable:
			if strict {
				return false
			}
		default:
			return false
		}
	}
	return passed
}

// SignalName explains an exit status above 128, which is how a shell and the
// container engines report a program that a signal ended.
func SignalName(exitCode int) string {
	names := map[syscall.Signal]string{
		syscall.SIGHUP: "SIGHUP", syscall.SIGINT: "SIGINT", syscall.SIGQUIT: "SIGQUIT",
		syscall.SIGILL: "SIGILL", syscall.SIGTRAP: "SIGTRAP", syscall.SIGABRT: "SIGABRT",
		syscall.SIGFPE: "SIGFPE", syscall.SIGKILL: "SIGKILL", syscall.SIGSEGV: "SIGSEGV",
		syscall.SIGPIPE: "SIGPIPE", syscall.SIGALRM: "SIGALRM", syscall.SIGTERM: "SIGTERM",
	}
	// SIGBUS and SIGSYS have other numbers on macOS, and the program ran on Linux.
	switch exitCode - 128 {
	case 7:
		return "SIGBUS"
	case 31:
		return "SIGSYS"
	}
	return names[syscall.Signal(exitCode-128)]
}

// JSON writes the report as one JSON object.
func (r *Report) JSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

// Text writes the report for a terminal.
func (r *Report) Text(w io.Writer, verbose bool) error {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DISTRIBUTION\tARCH\tRESULT\tTIME\tCOMPILER")
	for _, res := range r.Results {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", res.Distribution, res.arch(), res.Status, res.elapsed(), res.Compiler)
	}
	tw.Flush()
	if len(r.emulated()) > 0 {
		b.WriteString("\nEmulated results show whether the program works. Their times mean nothing.\n")
	}
	if verbose {
		for _, res := range r.Results {
			reason := res.Reason
			if reason == "" {
				reason = string(res.Status)
			}
			fmt.Fprintf(&b, "\n%s: %s\n", res.Distribution, reason)
			writeStep(&b, "build", res.Build, true)
			writeStep(&b, "run", res.Run, true)
		}
	} else {
		r.failures(&b)
		r.writeOutputs(&b)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// failures explains every result that is not a pass, with the end of its output.
func (r *Report) failures(b *strings.Builder) {
	for _, res := range r.Results {
		if res.Status == Pass {
			continue
		}
		fmt.Fprintf(b, "\n%s: %s\n", res.Distribution, res.Reason)
		writeStep(b, "build", res.Build, false)
		writeStep(b, "run", res.Run, false)
	}
}

// outputGroup is one output and the distributions on which it appeared.
type outputGroup struct {
	text      string
	truncated bool
	names     []string
}

// outputs groups what the program wrote, once for all distributions on which it
// wrote the same.
func (r *Report) outputs() []outputGroup {
	var groups []outputGroup
	for _, res := range r.Results {
		if res.Status != Pass || res.Run == nil {
			continue
		}
		out := outputGroup{text: res.Run.Stdout + res.Run.Stderr, truncated: res.Run.Truncated}
		i := slices.IndexFunc(groups, func(g outputGroup) bool { return g.text == out.text && g.truncated == out.truncated })
		if i < 0 {
			i = len(groups)
			groups = append(groups, out)
		}
		groups[i].names = append(groups[i].names, res.Distribution)
	}
	return groups
}

func (r *Report) writeOutputs(b *strings.Builder) {
	for _, g := range r.outputs() {
		names := strings.Join(g.names, ", ")
		if g.text == "" {
			fmt.Fprintf(b, "\nNo output on %s\n", names)
			continue
		}
		fmt.Fprintf(b, "\nOutput on %s:\n%s", names, indent(g.text, 0))
		if g.truncated {
			b.WriteString(dropped)
		}
	}
}

func (r Result) arch() string {
	if r.Emulated {
		return r.Arch + " (emulated)"
	}
	return r.Arch
}

// seconds is the time that the build and the run took together.
func (r Result) seconds() float64 {
	var total float64
	for _, s := range []*Step{r.Build, r.Run} {
		if s != nil {
			total += s.Duration
		}
	}
	return total
}

func (r Result) elapsed() string {
	if r.Build == nil && r.Run == nil {
		return "-"
	}
	return time.Duration(r.seconds() * float64(time.Second)).Round(10 * time.Millisecond).String()
}

// dropped follows output that was cut at the size limit.
const dropped = "    (more output was dropped)\n"

// tail is how many lines of a failed step are shown without --verbose.
const tail = 20

func writeStep(b *strings.Builder, name string, s *Step, verbose bool) {
	if s == nil {
		return
	}
	limit := tail
	if verbose {
		limit = 0
		fmt.Fprintf(b, "  %s: %q, exit status %d\n", name, s.Command, s.ExitCode)
	}
	for _, out := range []string{s.Stdout, s.Stderr} {
		b.WriteString(indent(out, limit))
	}
	if s.Truncated {
		b.WriteString(dropped)
	}
}

// indent prefixes every line. A limit above zero keeps only the last lines.
func indent(text string, limit int) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	skipped := ""
	if limit > 0 && len(lines) > limit {
		skipped = fmt.Sprintf("    (%d earlier lines, use --verbose to see them)\n", len(lines)-limit)
		lines = lines[len(lines)-limit:]
	}
	return skipped + "    " + strings.Join(lines, "\n    ") + "\n"
}
