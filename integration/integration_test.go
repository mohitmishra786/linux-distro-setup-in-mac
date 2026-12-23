//go:build integration

// Package integration runs the real command against a real container engine.
//
//	DISTROLAB_TEST_ON=alpine go test -tags integration ./integration
//
// DISTROLAB_TEST_ON names the distributions to test, separated by commas. CI uses
// it to test each one in its own job. Without it, the tests use the default set as
// far as this machine's architecture has it.
package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/report"
)

var (
	binary   string
	testdata string
	on       = os.Getenv("DISTROLAB_TEST_ON")
	engine   = "docker"
)

func TestMain(m *testing.M) {
	os.Exit(func() int {
		if e := os.Getenv("DISTROLAB_ENGINE"); e != "" {
			engine = e
		}
		if on == "" {
			list, err := catalog.Load()
			if err != nil {
				panic(err)
			}
			defaults, err := list.Select(nil)
			if err != nil {
				panic(err)
			}
			var names []string
			for _, d := range defaults {
				if d.Supports(runtime.GOARCH) {
					names = append(names, d.Name)
				}
			}
			on = strings.Join(names, ",")
		}
		dir, err := os.MkdirTemp("", "distrolab-integration-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		binary = filepath.Join(dir, "distrolab")
		if out, err := exec.Command("go", "build", "-o", binary, "../cmd/distrolab").CombinedOutput(); err != nil {
			fmt.Printf("%s", out)
			return 1
		}
		if testdata, err = filepath.Abs("../testdata"); err != nil {
			panic(err)
		}
		return m.Run()
	}())
}

// run calls distrolab in dir and returns its exit status and output.
func run(t *testing.T, dir string, args ...string) (status int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	var out, errOut bytes.Buffer
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &out, &errOut
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

// results calls "distrolab run" and checks its exit status. There is one result
// for each distribution under test.
func results(t *testing.T, dir string, want int, args ...string) []report.Result {
	t.Helper()
	status, stdout, stderr := run(t, dir, append([]string{"run", "--on", on, "--format", "json"}, args...)...)
	if status != want {
		t.Fatalf("exit status %d, want %d\n%s%s", status, want, stdout, stderr)
	}
	var r report.Report
	if err := json.Unmarshal([]byte(stdout), &r); err != nil {
		t.Fatalf("%v in %q", err, stdout)
	}
	if n := len(strings.Split(on, ",")); len(r.Results) != n {
		t.Fatalf("%d results for %d distributions", len(r.Results), n)
	}
	return r.Results
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// provides says which of the distributions under test have a toolchain. The
// others have to be reported as not available. The status is the one that
// distrolab should end with when the program passes.
func provides(t *testing.T, toolchain string) (has map[string]bool, status int) {
	t.Helper()
	list, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	dists, err := list.Select(strings.Split(on, ","))
	if err != nil {
		t.Fatal(err)
	}
	has, status = map[string]bool{}, 1
	for _, d := range dists {
		has[d.Name] = d.Provides(toolchain)
		if has[d.Name] {
			status = 0
		}
	}
	return has, status
}

func TestLanguages(t *testing.T) {
	for file, want := range map[string]struct{ output, toolchain string }{
		"hello.c": {"hello c\n", "c"}, "hello.cpp": {"hello c++\n", "c"},
		"hello.rs": {"hello rust\n", "rust"}, "hello.go": {"hello go\n", "go"},
	} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			has, status := provides(t, want.toolchain)
			// Without --project the Go file belongs to this repository's own
			// module, which asks for a newer Go than some distributions have.
			// Go compiles its standard library first, which takes minutes in the
			// virtual machine of a hosted Mac.
			for _, r := range results(t, filepath.Join(testdata, "languages"), status, "--project", ".", "--timeout", "5m", file) {
				if !has[r.Distribution] {
					if r.Status != report.Unavailable {
						t.Errorf("%s: got %s, want it to be not available", r.Distribution, r.Status)
					}
					continue
				}
				if r.Run.Stdout != want.output || r.Compiler == "" {
					t.Errorf("%s: got %q from %q", r.Distribution, r.Run.Stdout, r.Compiler)
				}
			}
		})
	}
}

func TestGoStaysAtTheDistributionsVersion(t *testing.T) {
	t.Parallel()
	has, _ := provides(t, "go")
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example\n\ngo 1.99.0\n")
	write(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n")
	for _, r := range results(t, dir, 1, "--network", "main.go") {
		if !has[r.Distribution] {
			continue // TestLanguages covers this
		}
		// Before 1.21, Go did not know versions with three parts.
		if !strings.Contains(r.Build.Stderr, "requires go >= 1.99.0") && !strings.Contains(r.Build.Stderr, "invalid go version '1.99.0'") {
			t.Errorf("%s: got %q", r.Distribution, r.Build.Stderr)
		}
	}
}

func TestProgramArguments(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, filepath.Join(testdata, "languages"), 0, "hello.c", "--", "a b;c") {
		if r.Run.Stdout != "hello a b;c\n" {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stdout)
		}
	}
}

func TestCrash(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, testdata, 1, "crash/crash.c") {
		if r.Status != report.Fail || r.Run.ExitCode != 139 || r.Run.Signal != "SIGSEGV" {
			t.Errorf("%s: got %+v, run %+v", r.Distribution, r, r.Run)
		}
	}
}

func TestHang(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, testdata, 1, "--timeout", "10s", "hang/hang.c") {
		if r.Status != report.Timeout || !strings.Contains(r.Reason, "the program did not finish within 10s") {
			t.Errorf("%s: got %s, %s", r.Distribution, r.Status, r.Reason)
		}
	}
}

func TestCompileError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "broken.c"), "int main(void) { return x; }\n")
	for _, r := range results(t, dir, 1, "broken.c") {
		if r.Status != report.Fail || r.Run != nil || !strings.Contains(r.Build.Stderr, "broken.c:1:") {
			t.Errorf("%s: got %+v, build %+v", r.Distribution, r, r.Build)
		}
	}
}

func TestHeaderInAnotherDirectoryAndSecondFile(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, filepath.Join(testdata, "header", "src"), 0, "main.c", "punctuation.c") {
		if r.Run.Stdout != "hello from a header!\n" {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stdout)
		}
	}
}

func TestOddNames(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a project, with;odd $(names)")
	name := "a b;touch injected;.c"
	write(t, filepath.Join(dir, name), "#include <stdio.h>\nint main(void) { puts(__FILE__); }\n")
	for _, r := range results(t, dir, 0, name) {
		if r.Run.Stdout != "./"+name+"\n" {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stdout)
		}
	}
}

func TestLibcDifference(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, testdata, 0, "libc/libc.c") {
		want := "glibc\n"
		if r.Distribution == "alpine" {
			want = "not glibc\n"
		}
		if r.Run.Stdout != want {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stdout)
		}
	}
}

func TestNativeArchitecture(t *testing.T) {
	t.Parallel()
	machine := map[string]string{"amd64": "x86_64\n", "arm64": "aarch64\n"}[runtime.GOARCH]
	for _, r := range results(t, testdata, 0, "--lang", "c", "--", "uname", "-m") {
		if r.Run.Stdout != machine || r.Emulated {
			t.Errorf("%s: got %q, emulated %v", r.Distribution, r.Run.Stdout, r.Emulated)
		}
	}
}

func TestCommandInACopyOfTheProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Makefile"), "test:\n\techo changed >file\n\tcat file\n")
	write(t, filepath.Join(dir, "file"), "original\n")
	for _, r := range results(t, dir, 0, "--", "make", "-s", "test") {
		if r.Run.Stdout != "changed\n" {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stdout)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(got) != "original\n" {
		t.Errorf("the project was changed: %q, %v", got, err)
	}
	for _, r := range results(t, dir, 1, "--", "touch", "/src/new") {
		if !strings.Contains(r.Run.Stderr, "Read-only") {
			t.Errorf("%s: got %q", r.Distribution, r.Run.Stderr)
		}
	}
}

func TestIsolation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "show.sh"), "id -u; ls /sys/class/net; grep NoNewPrivs /proc/self/status\n")
	for _, r := range results(t, dir, 0, "--", "sh", "show.sh") {
		if got := strings.Fields(r.Run.Stdout); !slices.Equal(got, []string{"10001", "lo", "NoNewPrivs:", "1"}) {
			t.Errorf("%s: got %q", r.Distribution, got)
		}
	}
	for _, r := range results(t, dir, 0, "--network", "--", "ls", "/sys/class/net") {
		if !strings.Contains(r.Run.Stdout, "eth0") {
			t.Errorf("%s: --network gave %q", r.Distribution, r.Run.Stdout)
		}
	}
}

func TestMemoryLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "eat.c"), `#include <stdlib.h>
#include <string.h>

int main(void) {
    for (;;) {
        char *p = malloc(1 << 20);
        if (!p) return 3;
        memset(p, 1, 1 << 20);
    }
}
`)
	for _, r := range results(t, dir, 1, "--memory", "256", "eat.c") {
		if r.Reason != "the program used more than the memory limit of 256 MiB" {
			t.Errorf("%s: got %q", r.Distribution, r.Reason)
		}
	}
}

func TestEndlessOutputIsCut(t *testing.T) {
	t.Parallel()
	for _, r := range results(t, testdata, 1, "--timeout", "5s", "--lang", "c", "--", "yes") {
		if r.Status != report.Timeout || !r.Run.Truncated || len(r.Run.Stdout) != 1<<20 {
			t.Errorf("%s: %s with %d bytes, truncated %v", r.Distribution, r.Status, len(r.Run.Stdout), r.Run.Truncated)
		}
	}
}

func TestBuildProducts(t *testing.T) {
	t.Parallel()
	// Docker takes a relative path with a colon for container:path.
	dir := t.TempDir()
	write(t, filepath.Join(dir, "hello.c"), "int main(void) { return 0; }\n")
	for _, r := range results(t, dir, 0, "--output", "./run-12:30", "hello.c") {
		file := filepath.Join(dir, "run-12:30", r.Distribution+"-"+r.Arch, "hello")
		data, err := os.ReadFile(file)
		if err != nil || !bytes.HasPrefix(data, []byte("\x7fELF")) {
			t.Errorf("%s: %s is not an ELF file: %v", r.Distribution, file, err)
		}
	}
}

// compare calls "distrolab diff" and returns the report.
func compare(t *testing.T, dir string, args ...string) report.Report {
	t.Helper()
	status, stdout, stderr := run(t, dir, append([]string{"diff", "--on", on, "--format", "json"}, args...)...)
	var r report.Report
	if err := json.Unmarshal([]byte(stdout), &r); err != nil || status != 0 {
		t.Fatalf("exit status %d, %v\n%s%s", status, err, stdout, stderr)
	}
	return r
}

func TestDiffReadsTheProgram(t *testing.T) {
	t.Parallel()
	for _, r := range compare(t, filepath.Join(testdata, "languages"), "hello.c").Results {
		if r.ELF == nil || r.ELF.Arch != r.Arch || r.ELF.Sections[".text"] == 0 || len(r.ELF.Libraries) == 0 {
			t.Errorf("%s: got %+v", r.Distribution, r.ELF)
		}
		if musl := r.ELF.LibC() == "musl"; musl != (r.Distribution == "alpine") || musl != (r.ELF.Glibc == "") {
			t.Errorf("%s: got the C library %s and glibc %q", r.Distribution, r.ELF.LibC(), r.ELF.Glibc)
		}
	}
}

func TestDiffOfACommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "app.c"), "int main(void) { return 0; }\n")
	write(t, filepath.Join(dir, "distrolab.toml"), "command = [\"make\"]\nbinary = \"app\"\n")
	write(t, filepath.Join(dir, "Makefile"), "app: app.c\n\tgcc -o $@ $<\n")
	for _, r := range compare(t, dir).Results {
		if r.ELF == nil || r.Build != nil {
			t.Errorf("%s: got %+v", r.Distribution, r)
		}
	}
}

// TestDefaultSet checks the differences this project started from. It needs the
// whole default set, so CI runs it in a job of its own. When a distribution
// changes its defaults this test fails, and the table has to be updated.
func TestDefaultSet(t *testing.T) {
	want := map[string]struct {
		typ, libc      string
		bindNow, stack bool
	}{
		"ubuntu-24.04":  {"PIE", "glibc", true, true},
		"debian-stable": {"PIE", "glibc", false, false},
		"alpine":        {"PIE", "musl", true, true},
		"fedora":        {"not PIE", "glibc", false, false},
		"ubuntu-26.04":  {"PIE", "glibc", true, true},
		"opensuse-leap": {"not PIE", "glibc", false, false},
		"rocky":         {"not PIE", "glibc", false, false},
		"arch":          {"PIE", "glibc", false, true},
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "buffer.c"), `#include <stdio.h>
#include <string.h>

int main(int argc, char **argv) {
    char text[64];
    strcpy(text, argc > 1 ? argv[1] : "hello");
    puts(text);
}
`)
	r := compare(t, dir, "buffer.c")
	for _, res := range r.Results {
		w, ok := want[res.Distribution]
		if !ok || res.ELF == nil {
			t.Errorf("%s: no expected values, or no program: %+v", res.Distribution, res)
			continue
		}
		e := res.ELF
		if e.Type != w.typ || e.LibC() != w.libc || e.BindNow != w.bindNow || e.StackProtector != w.stack {
			t.Errorf("%s: got %s, %s, immediate binding %v, stack protector %v, want %+v",
				res.Distribution, e.Type, e.LibC(), e.BindNow, e.StackProtector, w)
		}
	}
	if !report.Unexpected(r.Properties) {
		t.Error("no difference was reported")
	}
}

// check calls "distrolab check" and returns the result of each distribution.
func check(t *testing.T, on, dir string, want int, args ...string) map[string]report.Result {
	t.Helper()
	status, stdout, stderr := run(t, dir, append([]string{"check", "--on", on, "--format", "json"}, args...)...)
	var r report.Report
	if err := json.Unmarshal([]byte(stdout), &r); err != nil || status != want {
		t.Fatalf("exit status %d, want %d, %v\n%s%s", status, want, err, stdout, stderr)
	}
	out := map[string]report.Result{}
	for _, res := range r.Results {
		out[res.Distribution] = res
	}
	return out
}

func TestCheckAProgramWhereItWasBuilt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, built := range results(t, filepath.Join(testdata, "languages"), 0, "--output", filepath.Join(dir, "out"), "hello.c") {
		r := check(t, built.Distribution, built.Output, 0, "hello")[built.Distribution]
		if r.Reason != "started" || len(r.Missing) > 0 || r.Run.Stdout != "hello --version\n" {
			t.Errorf("%s: got %q, missing %v, output %q", built.Distribution, r.Reason, r.Missing, r.Run.Stdout)
		}
	}
}

func TestCheckACrash(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, built := range results(t, testdata, 1, "--output", filepath.Join(dir, "out"), "crash/crash.c") {
		r := check(t, built.Distribution, built.Output, 1, "crash")[built.Distribution]
		if !strings.HasPrefix(r.Reason, "started, then the program was ended by SIGSEGV") {
			t.Errorf("%s: got %q", built.Distribution, r.Reason)
		}
	}
}

// TestDefaultSetNewerGlibc builds a program on Fedora that needs glibc 2.42.
func TestDefaultSetNewerGlibc(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	if status, stdout, stderr := run(t, testdata, "run", "--on", "fedora", "--output", out, "newglibc/gettid.c"); status != 0 {
		t.Fatalf("exit status %d\n%s%s", status, stdout, stderr)
	}
	built, err := filepath.Glob(filepath.Join(out, "fedora-*"))
	if err != nil || len(built) != 1 {
		t.Fatalf("got %v, %v", built, err)
	}
	got := check(t, "fedora,debian-stable,alpine", built[0], 1, "gettid")

	if r := got["fedora"]; r.Status != report.Pass {
		t.Errorf("fedora: got %+v", r)
	}
	debian := got["debian-stable"]
	if debian.Status != report.Fail || len(debian.Missing) != 1 ||
		debian.Missing[0].Name != "GLIBC_2.42" || !slices.Equal(debian.Missing[0].Symbols, []string{"pthread_gettid_np"}) ||
		!strings.Contains(debian.Run.Stderr, "GLIBC_2.42") {
		t.Errorf("debian-stable: got %q, missing %+v", debian.Reason, debian.Missing)
	}
	alpine := got["alpine"]
	if alpine.Status != report.Fail || !strings.HasPrefix(alpine.Reason, "will not start: the dynamic loader /lib") {
		t.Errorf("alpine: got %q", alpine.Reason)
	}
}

// containers lists the containers that mount project. The tests give each project
// directory to one run at a time, so they belong to that run.
func containers(t *testing.T, project string) []string {
	t.Helper()
	out, err := exec.Command(engine, "ps", "--all", "--quiet", "--filter", "label=distrolab=container").Output()
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, id := range strings.Fields(string(out)) {
		// Other tests remove their containers meanwhile, so an error is normal.
		mounts, err := exec.Command(engine, "inspect", "--format", "{{range .Mounts}}{{println .Source}}{{end}}", id).Output()
		if err == nil && slices.Contains(strings.Split(string(mounts), "\n"), project) {
			found = append(found, id)
		}
	}
	return found
}

func TestInterruptLeavesNoContainers(t *testing.T) {
	t.Parallel()
	stopLeavesNoContainers(t, func(cmd *exec.Cmd, _ io.Closer) error { return cmd.Process.Signal(syscall.SIGINT) })
}

// The VS Code extension stops a run by closing the standard input.
func TestClosedInputLeavesNoContainers(t *testing.T) {
	t.Parallel()
	stopLeavesNoContainers(t, func(_ *exec.Cmd, stdin io.Closer) error { return stdin.Close() })
}

func stopLeavesNoContainers(t *testing.T, stop func(*exec.Cmd, io.Closer) error) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(testdata, "hang", "hang.c"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "hang.c"), string(source))

	results(t, dir, 0, "--", "true") // builds the images if they are missing

	cmd := exec.Command(binary, "run", "--on", on, "hang.c")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DISTROLAB_STOP_WITH_STDIN=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	for deadline := time.Now().Add(time.Minute); len(containers(t, dir)) == 0; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no container appeared")
		}
	}
	if err := stop(cmd, stdin); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if status := cmd.ProcessState.ExitCode(); status != 130 {
		t.Errorf("exit status %d, want 130", status)
	}
	if left := containers(t, dir); len(left) > 0 {
		t.Errorf("containers left behind: %v", left)
	}
}

// The data file has to match the registry it was taken from.
func TestArchitecturesMatchTheRegistry(t *testing.T) {
	t.Parallel()
	list, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	dists, err := list.Select(strings.Split(on, ","))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dists {
		out, err := exec.Command(engine, "manifest", "inspect", d.Reference()).Output()
		if err != nil {
			t.Errorf("%s: %v", d.Name, err)
			continue
		}
		var index struct {
			Manifests []struct {
				Platform struct{ OS, Architecture string }
			}
		}
		if err := json.Unmarshal(out, &index); err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, m := range index.Manifests {
			if a := m.Platform.Architecture; m.Platform.OS == "linux" && (a == "amd64" || a == "arm64") {
				found = append(found, a)
			}
		}
		slices.Sort(found)
		if !slices.Equal(found, d.Architectures) {
			t.Errorf("%s: the registry has %v, the list says %v", d.Name, found, d.Architectures)
		}
	}
}
