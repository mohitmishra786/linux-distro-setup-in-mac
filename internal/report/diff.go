package report

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mohitmishra786/distrolab/internal/elfinfo"
)

// Property is one line of a comparison.
type Property struct {
	Name        string  `json:"name"`
	Differs     bool    `json:"differs"`
	Expected    bool    `json:"expected"` // listed under expected_differences in distrolab.toml
	Values      []Value `json:"values"`
	Explanation string  `json:"explanation"`
}

// Value is one value and the distributions that have it.
type Value struct {
	Value         string   `json:"value"`
	Distributions []string `json:"distributions"`
}

// property says how to read one property from a result. The second return value
// is false when the result does not have it, for example after a failed build.
type property struct {
	name        string
	explanation string
	compiler    bool // depends on how the distribution set up its compiler
	value       func(Result) (string, bool)
}

func fromELF(read func(*elfinfo.Info) string) func(Result) (string, bool) {
	return func(r Result) (string, bool) {
		if r.ELF == nil {
			return "", false
		}
		return read(r.ELF), true
	}
}

func fromRun(read func(*Step) string) func(Result) (string, bool) {
	return func(r Result) (string, bool) {
		if r.Run == nil || r.Status == Error {
			return "", false
		}
		if r.Status == Timeout {
			return "did not finish", true
		}
		return read(r.Run), true
	}
}

var properties = func() []property {
	list := []property{
		{"compiler", "Each distribution packages its own version of the compiler.", false,
			func(r Result) (string, bool) { return compilerVersion(r.Compiler), r.Compiler != "" }},
		{"type", "GCC makes position independent executables (PIE) by default only when the distribution configures it with --enable-default-pie.", true,
			fromELF(func(i *elfinfo.Info) string { return i.Type })},
		{"c library", "The C library brings its own dynamic loader, and some functions behave differently in musl and glibc.", false,
			fromELF((*elfinfo.Info).LibC)},
		{"interpreter", "The C library and the architecture decide where the dynamic loader is. A program starts only where its loader exists at this path.", false,
			fromELF(func(i *elfinfo.Info) string { return orNone(i.Interpreter) })},
		{"libraries", "These are the names the linker recorded. The program starts only where all of them exist.", false,
			fromELF(func(i *elfinfo.Info) string { return orNone(strings.Join(i.Libraries, ", ")) })},
		{"glibc needed", "A program uses the newest version of each function that glibc had where it was built, and does not start with an older glibc.", false,
			fromELF(func(i *elfinfo.Info) string { return orNone(i.Glibc) })},
		{"relro", "Full RELRO makes the table of function addresses read-only after start. It needs immediate binding.", true,
			fromELF(func(i *elfinfo.Info) string { return i.RELRO })},
		{"binding", "With immediate binding (-z now) the loader resolves every function at start. Some distributions make it the default.", true,
			fromELF(func(i *elfinfo.Info) string {
				switch {
				case i.BindNow:
					return "immediate"
				case i.LibC() == "static":
					return "static"
				}
				return "lazy"
			})},
		{"stack protector", "GCC adds stack checks by default only when the distribution turns them on. Functions without a local array get none in either case.", true,
			fromELF(func(i *elfinfo.Info) string { return yesNo(i.StackProtector) })},
		{"fortify", "Checked functions such as __printf_chk replace the plain ones when _FORTIFY_SOURCE is set and optimization is on. Some distributions set it by default.", true,
			fromELF(func(i *elfinfo.Info) string { return orNone(strings.Join(i.Fortified, ", ")) })},
		{"branch protection", "The linker marks a program for IBT and SHSTK (x86) or BTI and PAC (Arm) only when the compiler and the C library's startup files all support it.", true,
			fromELF(func(i *elfinfo.Info) string { return orNone(strings.Join(i.BranchProtection, ", ")) })},
		{"build id", "The linker writes a build ID when the distribution configures GCC to ask for one.", true,
			fromELF(func(i *elfinfo.Info) string {
				if i.BuildID == "" {
					return "none"
				}
				return fmt.Sprintf("%d bytes", len(i.BuildID)/2)
			})},
	}
	for _, section := range elfinfo.Sections {
		list = append(list, property{"size of " + section,
			"Sizes follow from the compiler version, its default options and the startup files.", false,
			fromELF(func(i *elfinfo.Info) string { return strconv.FormatUint(i.Sections[section], 10) })})
	}
	return append(list,
		property{"exit status", "The program itself behaved differently.", false,
			fromRun(func(s *Step) string {
				if s.Signal != "" {
					return fmt.Sprintf("%d (%s)", s.ExitCode, s.Signal)
				}
				return strconv.Itoa(s.ExitCode)
			})},
		property{"output", "The program itself behaved differently.", false,
			fromRun(func(s *Step) string { return shortOutput(s) })})
}()

// PropertyNames lists the properties a comparison looks at.
func PropertyNames() []string {
	var names []string
	for _, p := range properties {
		names = append(names, p.name)
	}
	return names
}

// Compare groups the results by the value of each property. A property that no
// result has is left out.
func Compare(results []Result, expected []string) []Property {
	var out []Property
	for _, p := range properties {
		entry := Property{Name: p.name, Explanation: p.explanation, Expected: slices.Contains(expected, p.name)}
		for _, r := range results {
			value, ok := p.value(r)
			if !ok {
				continue
			}
			i := slices.IndexFunc(entry.Values, func(v Value) bool { return v.Value == value })
			if i < 0 {
				i = len(entry.Values)
				entry.Values = append(entry.Values, Value{Value: value})
			}
			entry.Values[i].Distributions = append(entry.Values[i].Distributions, r.Distribution)
		}
		if len(entry.Values) == 0 {
			continue
		}
		entry.Differs = len(entry.Values) > 1
		if entry.Differs && p.name == "output" {
			entry.Explanation += firstDifference(results, entry.Values)
		}
		out = append(out, entry)
	}
	return out
}

// Unexpected reports whether a property differs that was not listed as expected.
func Unexpected(properties []Property) bool {
	return slices.ContainsFunc(properties, func(p Property) bool { return p.Differs && !p.Expected })
}

// compilerDefaults reports whether a property that differs depends on how the
// distributions set up their compilers.
func compilerDefaults(list []Property) bool {
	return slices.ContainsFunc(properties, func(p property) bool {
		return p.compiler && slices.ContainsFunc(list, func(e Property) bool { return e.Name == p.name && e.Differs })
	})
}

var versionNumber = regexp.MustCompile(`\d+\.\d+(\.\d+)*`)

// compilerVersion shortens "gcc (Debian 14.2.0-19) 14.2.0" to "gcc 14.2.0".
func compilerVersion(line string) string {
	name, _, _ := strings.Cut(line, " ")
	if v := versionNumber.FindString(line); v != "" {
		return name + " " + v
	}
	return line
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// shortOutput returns one short line as it is, and stands for longer output with
// its size and a checksum.
func shortOutput(s *Step) string {
	text := strings.TrimSuffix(s.Stdout, "\n")
	switch {
	case s.Stdout == "":
		return "none"
	case len(text) <= 60 && !strings.Contains(text, "\n"):
		return strconv.Quote(text)
	}
	sum := sha256.Sum256([]byte(s.Stdout))
	return fmt.Sprintf("%d lines, sha256 %s", strings.Count(text, "\n")+1, hex.EncodeToString(sum[:4]))
}

// firstDifference shows the first line in which the first two values differ.
func firstDifference(results []Result, values []Value) string {
	lines := func(name string) []string {
		i := slices.IndexFunc(results, func(r Result) bool { return r.Distribution == name })
		return strings.Split(results[i].Run.Stdout, "\n")
	}
	a, b := values[0].Distributions[0], values[1].Distributions[0]
	la, lb := lines(a), lines(b)
	for i := range max(len(la), len(lb)) {
		get := func(l []string) string {
			if i >= len(l) {
				return "nothing"
			}
			if r := []rune(l[i]); len(r) > 60 {
				return strconv.Quote(string(r[:60])) + "..."
			}
			return strconv.Quote(l[i])
		}
		if va, vb := get(la), get(lb); va != vb {
			return fmt.Sprintf(" First difference, line %d: %s on %s, %s on %s.", i+1, va, a, vb, b)
		}
	}
	return ""
}
