package report

import (
	"strings"
	"testing"
)

func TestAllPassed(t *testing.T) {
	for _, test := range []struct {
		statuses     []Status
		want, strict bool
	}{
		{[]Status{Pass, Pass}, true, true},
		{[]Status{Pass, Unavailable}, true, false},
		{[]Status{Unavailable, Unavailable}, false, false},
		{[]Status{Pass, Fail}, false, false},
		{[]Status{Pass, Timeout}, false, false},
		{[]Status{Pass, Error}, false, false},
		{nil, false, false},
	} {
		var results []Result
		for _, s := range test.statuses {
			results = append(results, Result{Status: s})
		}
		if got := AllPassed(results, false); got != test.want {
			t.Errorf("%v: got %v", test.statuses, got)
		}
		if got := AllPassed(results, true); got != test.strict {
			t.Errorf("%v, strict: got %v", test.statuses, got)
		}
	}
}

func TestSignalNamesAreLinuxNumbers(t *testing.T) {
	for code, want := range map[int]string{139: "SIGSEGV", 134: "SIGABRT", 135: "SIGBUS", 159: "SIGSYS", 137: "SIGKILL", 1: "", 0: "", 128: ""} {
		if got := SignalName(code); got != want {
			t.Errorf("%d: got %q, want %q", code, got, want)
		}
	}
}

func text(t *testing.T, verbose bool, results ...Result) string {
	t.Helper()
	var b strings.Builder
	if err := (&Report{Results: results}).Text(&b, verbose); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTextGroupsEqualOutput(t *testing.T) {
	run := func(name, out string) Result {
		return Result{Distribution: name, Status: Pass, Run: &Step{Stdout: out}}
	}
	got := text(t, false, run("debian", "glibc\n"), run("alpine", "not glibc\n"), run("fedora", "glibc\n"))
	for _, want := range []string{"Output on debian, fedora:\n    glibc\n", "Output on alpine:\n    not glibc\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestTextSaysWhenOutputWasDropped(t *testing.T) {
	got := text(t, false,
		Result{Distribution: "debian", Status: Pass, Run: &Step{Stdout: "x\n"}},
		Result{Distribution: "fedora", Status: Pass, Run: &Step{Stdout: "x\n", Truncated: true}})
	if !strings.Contains(got, "Output on debian:\n    x\n\n") || !strings.Contains(got, "Output on fedora:\n    x\n"+dropped) {
		t.Errorf("got:\n%s", got)
	}
}

func TestTextMarksEmulation(t *testing.T) {
	got := text(t, false, Result{Distribution: "arch", Arch: "amd64", Emulated: true, Status: Pass})
	if !strings.Contains(got, "amd64 (emulated)") {
		t.Errorf("got:\n%s", got)
	}
}

func TestTextShortensAFailure(t *testing.T) {
	step := &Step{Stderr: strings.Repeat("line\n", 50), ExitCode: 1}
	res := Result{Distribution: "fedora", Status: Fail, Reason: "the build ended with exit status 1", Build: step}
	if got := text(t, false, res); strings.Count(got, "line\n") != tail || !strings.Contains(got, "30 earlier lines") {
		t.Errorf("got:\n%s", got)
	}
	if got := text(t, true, res); strings.Count(got, "line\n") != 50 {
		t.Errorf("got:\n%s", got)
	}
}
