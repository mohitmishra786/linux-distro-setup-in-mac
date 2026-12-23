// Package report defines the result of a run and prints it.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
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
	Files   []string `json:"files,omitempty"`
	Command []string `json:"command,omitempty"`
	Passed  bool     `json:"passed"`
	Results []Result `json:"results"`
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
	emulated := false
	for _, res := range r.Results {
		arch := res.Arch
		if res.Emulated {
			arch += " (emulated)"
			emulated = true
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", res.Distribution, arch, res.Status, res.elapsed(), res.Compiler)
	}
	tw.Flush()
	if emulated {
		b.WriteString("\nEmulated results show whether the program works. Their times mean nothing.\n")
	}
	for _, res := range r.Results {
		if res.Status != Pass {
			fmt.Fprintf(&b, "\n%s: %s\n", res.Distribution, res.Reason)
		} else if verbose {
			fmt.Fprintf(&b, "\n%s: %s\n", res.Distribution, res.Status)
		}
		if res.Status != Pass || verbose {
			writeStep(&b, "build", res.Build, verbose)
			writeStep(&b, "run", res.Run, verbose)
		}
	}
	if !verbose {
		r.writeOutputs(&b)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// writeOutputs prints what the program wrote, once for all distributions on
// which it wrote the same.
func (r *Report) writeOutputs(b *strings.Builder) {
	type output struct {
		text      string
		truncated bool
	}
	var order []output
	groups := map[output][]string{}
	for _, res := range r.Results {
		if res.Status != Pass || res.Run == nil {
			continue
		}
		out := output{res.Run.Stdout + res.Run.Stderr, res.Run.Truncated}
		if groups[out] == nil {
			order = append(order, out)
		}
		groups[out] = append(groups[out], res.Distribution)
	}
	for _, out := range order {
		names := strings.Join(groups[out], ", ")
		if out.text == "" {
			fmt.Fprintf(b, "\nNo output on %s\n", names)
			continue
		}
		fmt.Fprintf(b, "\nOutput on %s:\n%s", names, indent(out.text, 0))
		if out.truncated {
			b.WriteString(dropped)
		}
	}
}

func (r Result) elapsed() string {
	var total float64
	for _, s := range []*Step{r.Build, r.Run} {
		if s != nil {
			total += s.Duration
		}
	}
	if r.Build == nil && r.Run == nil {
		return "-"
	}
	return time.Duration(total * float64(time.Second)).Round(10 * time.Millisecond).String()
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
