package report

import (
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
)

// Markdown writes a run as a table, followed by the output.
func (r *Report) Markdown(w io.Writer) error {
	var b strings.Builder
	r.markdownResults(&b)
	for _, g := range r.outputs() {
		fmt.Fprintf(&b, "\nOutput on %s:\n\n%s", strings.Join(g.names, ", "), fence(orNone(g.text)))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func (r *Report) markdownResults(b *strings.Builder) {
	b.WriteString("| Distribution | Architecture | Result | Compiler |\n|---|---|---|---|\n")
	for _, res := range r.Results {
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", cell(res.name()), cell(res.arch()), res.Status, cell(res.Compiler))
	}
	for _, res := range r.Results {
		if res.Status == Pass {
			continue
		}
		fmt.Fprintf(b, "\n**%s:** %s\n", res.name(), cell(res.Reason))
		for _, s := range []*Step{res.Build, res.Run} {
			if s != nil && s.Stdout+s.Stderr != "" {
				b.WriteString("\n" + fence(lastLines(s.Stdout+s.Stderr, tail)))
			}
		}
	}
}

// DiffText writes a comparison for a terminal. Without all, only the properties
// that differ are printed.
func (r *Report) DiffText(w io.Writer, all bool) error {
	var b strings.Builder
	if r.failures(&b); b.Len() > 0 {
		b.WriteString("\n")
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PROPERTY\tVALUE\tDISTRIBUTIONS")
	shown := r.shown(all)
	for _, p := range shown {
		name := p.Name
		if p.Differs && p.Expected {
			name += " (expected)"
		}
		for _, v := range p.Values {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", name, v.Value, strings.Join(v.Distributions, ", "))
			name = ""
		}
	}
	tw.Flush()
	if len(shown) == 0 {
		b.WriteString("\nNo property differs.\n")
	}
	explained := map[string]bool{}
	for _, p := range shown {
		// All section sizes have the same explanation.
		if p.Differs && !explained[p.Explanation] {
			explained[p.Explanation] = true
			fmt.Fprintf(&b, "\n%s: %s", label(p.Name), p.Explanation)
		}
	}
	if len(explained) > 0 {
		b.WriteString("\n")
	}
	if links := r.links(); len(links) > 0 {
		b.WriteString("\nWhat the distributions say about their compiler's defaults:\n")
		for _, l := range links {
			fmt.Fprintf(&b, "  %s: %s\n", l[0], l[1])
		}
	}
	if emulated := r.emulated(); len(emulated) > 0 {
		fmt.Fprintf(&b, "\nEmulated: %s\n", strings.Join(emulated, ", "))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// DiffMarkdown writes a comparison as a table with a column for each
// distribution.
func (r *Report) DiffMarkdown(w io.Writer, all bool) error {
	var b strings.Builder
	if slices.ContainsFunc(r.Results, func(res Result) bool { return res.Status != Pass }) {
		r.markdownResults(&b)
		b.WriteString("\n")
	}
	shown := r.shown(all)
	if len(shown) == 0 {
		b.WriteString("No property differs.\n")
	} else {
		b.WriteString("| Property |")
		for _, res := range r.Results {
			fmt.Fprintf(&b, " %s |", cell(res.name()))
		}
		b.WriteString("\n|---|" + strings.Repeat("---|", len(r.Results)) + "\n")
	}
	for _, p := range shown {
		fmt.Fprintf(&b, "| %s |", cell(p.Name))
		for _, res := range r.Results {
			value := "not tested"
			for _, v := range p.Values {
				if slices.Contains(v.Distributions, res.Distribution) {
					value = v.Value
				}
			}
			fmt.Fprintf(&b, " %s |", cell(value))
		}
		b.WriteString("\n")
	}
	explained := map[string]bool{}
	for _, p := range shown {
		if p.Differs && !explained[p.Explanation] {
			if len(explained) == 0 {
				b.WriteString("\n")
			}
			explained[p.Explanation] = true
			fmt.Fprintf(&b, "- **%s.** %s\n", capital(label(p.Name)), cell(p.Explanation))
		}
	}
	if links := r.links(); len(links) > 0 {
		b.WriteString("\nWhat the distributions say about their compiler's defaults: ")
		for i, l := range links {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "[%s](%s)", l[0], l[1])
		}
		b.WriteString(".\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// CheckText writes where an existing program starts.
func (r *Report) CheckText(w io.Writer, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n\n", strings.Join(r.Files, ", "), r.needs())
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DISTRIBUTION\tARCH\tRESULT\tDETAIL")
	for _, res := range r.Results {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", res.Distribution, res.arch(), res.Status, res.Reason)
	}
	tw.Flush()
	if verbose {
		for _, res := range r.Results {
			fmt.Fprintf(&b, "\n%s:\n", res.Distribution)
			writeStep(&b, "run", res.Run, true)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// CheckMarkdown writes where an existing program starts as a table.
func (r *Report) CheckMarkdown(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n\n| Distribution | Architecture | Result | Detail |\n|---|---|---|---|\n",
		cell(strings.Join(r.Files, ", ")), cell(r.needs()))
	for _, res := range r.Results {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", res.Distribution, cell(res.arch()), res.Status, cell(res.Reason))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// needs sums up what the program that is checked asks of a system.
func (r *Report) needs() string {
	parts := []string{r.Binary.Arch, r.Binary.Type}
	if r.Binary.Interpreter != "" {
		parts = append(parts, r.Binary.LibC())
	}
	if r.Binary.Glibc != "" {
		parts = append(parts, r.Binary.Glibc+" or newer")
	}
	s := strings.Join(parts, " ")
	if len(r.Binary.Libraries) > 0 {
		s += ", libraries: " + strings.Join(r.Binary.Libraries, ", ")
	}
	return s
}

func (r *Report) shown(all bool) []Property {
	var out []Property
	for _, p := range r.Properties {
		if all || p.Differs {
			out = append(out, p)
		}
	}
	return out
}

// links returns the distribution and the address of each page about compiler
// defaults, when a difference depends on them.
func (r *Report) links() [][2]string {
	var out [][2]string
	if !compilerDefaults(r.Properties) {
		return nil
	}
	for _, res := range r.Results {
		if res.Documentation != "" {
			out = append(out, [2]string{res.Distribution, res.Documentation})
		}
	}
	return out
}

func (r *Report) emulated() []string {
	var out []string
	for _, res := range r.Results {
		if res.Emulated {
			out = append(out, res.Distribution)
		}
	}
	return out
}

func (r Result) name() string {
	if r.Emulated {
		return r.Distribution + " (emulated)"
	}
	return r.Distribution
}

// label joins the properties that share an explanation under one name.
func label(name string) string {
	if strings.HasPrefix(name, "size of ") {
		return "sizes"
	}
	return name
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// cell makes text safe inside a table.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ", "<", "&lt;", "`", "\\`").Replace(s)
}

// fence puts text into a code block with a fence that does not occur in it.
func fence(text string) string {
	marks := "```"
	for strings.Contains(text, marks) {
		marks += "`"
	}
	return marks + "text\n" + strings.TrimSuffix(text, "\n") + "\n" + marks + "\n"
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name    string        `xml:"name,attr"`
	Class   string        `xml:"classname,attr"`
	Time    string        `xml:"time,attr"`
	Failure *junitMessage `xml:"failure"`
	Error   *junitMessage `xml:"error"`
	Skipped *junitMessage `xml:"skipped"`
	Stdout  string        `xml:"system-out,omitempty"`
	Stderr  string        `xml:"system-err,omitempty"`
}

type junitMessage struct {
	Message string `xml:"message,attr"`
}

// JUnit writes one test case for each distribution. With strict, a distribution
// that is not available counts as a failure and not as skipped.
func (r *Report) JUnit(w io.Writer, strict bool) error {
	suite := junitSuite{Name: "distrolab", Tests: len(r.Results)}
	for _, res := range r.Results {
		c := junitCase{Name: res.name(), Class: "distrolab." + res.arch(), Time: fmt.Sprintf("%.3f", res.seconds())}
		for _, s := range []*Step{res.Build, res.Run} {
			if s != nil {
				c.Stdout += s.Stdout
				c.Stderr += s.Stderr
			}
		}
		message := &junitMessage{Message: res.Reason}
		switch {
		case res.Status == Fail, res.Status == Timeout, res.Status == Unavailable && strict:
			c.Failure = message
			suite.Failures++
		case res.Status == Error:
			c.Error = message
			suite.Errors++
		case res.Status == Unavailable:
			c.Skipped = message
			suite.Skipped++
		}
		suite.Cases = append(suite.Cases, c)
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(suite); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}
