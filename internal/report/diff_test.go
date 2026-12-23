package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/mohitmishra786/distrolab/internal/elfinfo"
)

func compared(name, compiler, typ, out string) Result {
	return Result{
		Distribution: name, Status: Pass, Compiler: compiler, Arch: "arm64",
		Run: &Step{Stdout: out},
		ELF: &elfinfo.Info{Type: typ, Interpreter: "/lib/ld-linux-aarch64.so.1", Libraries: []string{"libc.so.6"}},
	}
}

func find(t *testing.T, list []Property, name string) Property {
	t.Helper()
	i := slices.IndexFunc(list, func(p Property) bool { return p.Name == name })
	if i < 0 {
		t.Fatalf("no property %q", name)
	}
	return list[i]
}

func TestCompare(t *testing.T) {
	results := []Result{
		compared("debian", "gcc (Debian 14.2.0-19) 14.2.0", "PIE", "one\ntwo\n"),
		compared("fedora", "gcc (GCC) 16.2.1 20261029 (Red Hat 16.2.1-3)", "not PIE", "one\nthree\n"),
		compared("alpine", "gcc (Alpine 15.2.0) 15.2.0", "PIE", "one\ntwo\n"),
		{Distribution: "arch", Status: Unavailable},
	}
	list := Compare(results, []string{"compiler"})

	typ := find(t, list, "type")
	if !typ.Differs || typ.Expected || len(typ.Values) != 2 || !slices.Equal(typ.Values[0].Distributions, []string{"debian", "alpine"}) {
		t.Errorf("type: got %+v", typ)
	}
	compiler := find(t, list, "compiler")
	if !compiler.Differs || !compiler.Expected || compiler.Values[1].Value != "gcc 16.2.1" {
		t.Errorf("compiler: got %+v", compiler)
	}
	if libs := find(t, list, "libraries"); libs.Differs {
		t.Errorf("libraries: got %+v", libs)
	}
	if out := find(t, list, "output"); !strings.Contains(out.Explanation, `line 2: "two" on debian, "three" on fedora`) {
		t.Errorf("output: got %+v", out)
	}
	if !Unexpected(list) {
		t.Error("the different type was not reported as unexpected")
	}
	if Unexpected(Compare(results, []string{"compiler", "type", "output"})) {
		t.Error("differences that were all expected count as unexpected")
	}
}

func TestCompareAfterAFailedBuild(t *testing.T) {
	list := Compare([]Result{
		{Distribution: "debian", Status: Fail, Compiler: "gcc (Debian 14.2.0-19) 14.2.0", Build: &Step{ExitCode: 1}},
	}, nil)
	if len(list) != 1 || list[0].Name != "compiler" {
		t.Errorf("got %+v", list)
	}
}

func TestCompilerVersion(t *testing.T) {
	for line, want := range map[string]string{
		"gcc (Ubuntu 13.3.0-6ubuntu2~24.04.2) 13.3.0":  "gcc 13.3.0",
		"gcc (SUSE Linux) 15.3.0":                      "gcc 15.3.0",
		"rustc 1.85.0 (4d91de4e4 2025-02-17) (Debian)": "rustc 1.85.0",
		"go version go1.24.4 linux/arm64":              "go 1.24.4",
	} {
		if got := compilerVersion(line); got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

func TestDiffFormats(t *testing.T) {
	r := &Report{Results: []Result{
		compared("debian", "gcc (Debian 14.2.0-19) 14.2.0", "PIE", "a|b\n"),
		compared("fedora", "gcc (GCC) 16.2.1", "not PIE", "a|b\n"),
	}}
	r.Results[0].Documentation = "https://example.org/debian"
	r.Properties = Compare(r.Results, nil)

	var text, all, markdown strings.Builder
	if err := r.DiffText(&text, false); err != nil {
		t.Fatal(err)
	}
	if err := r.DiffText(&all, true); err != nil {
		t.Fatal(err)
	}
	if err := r.DiffMarkdown(&markdown, true); err != nil {
		t.Fatal(err)
	}
	if got := text.String(); strings.Contains(got, "libraries") || !strings.Contains(got, "not PIE") ||
		!strings.Contains(got, "https://example.org/debian") {
		t.Errorf("text:\n%s", got)
	}
	if !strings.Contains(all.String(), "libraries") {
		t.Errorf("all:\n%s", all.String())
	}
	for _, want := range []string{"| Property | debian | fedora |", "| type | PIE | not PIE |", `| output | "a\|b" | "a\|b" |`} {
		if !strings.Contains(markdown.String(), want) {
			t.Errorf("missing %q in:\n%s", want, markdown.String())
		}
	}
}
