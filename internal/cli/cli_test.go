package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/report"
)

// These tests replace the container engine with this test program under the name
// docker. It records its arguments and answers as the scenario says. So they run
// where there is no engine, such as the hosted macOS runners.

func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "docker" {
		os.Exit(fakeEngine(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeEngine(args []string) int {
	scenario := os.Getenv("FAKE_SCENARIO")
	line, _ := json.Marshal(args)
	log, err := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(log, "%s\n", line)
	log.Close()

	if scenario == "engine goes away" {
		// It is gone from the moment the container has to be removed.
		if data, _ := os.ReadFile(os.Getenv("FAKE_LOG")); strings.Contains(string(data), `["rm"`) {
			fmt.Fprintln(os.Stderr, "Cannot connect to the Docker daemon")
			return 1
		}
	}

	switch args[0] {
	case "info":
		if scenario == "engine down" {
			fmt.Println(`{"ServerErrors":["Cannot connect to the Docker daemon"]}`)
			return 1
		}
		fmt.Println(`{"ServerVersion":"28.0.4","Architecture":"aarch64","NCPU":8,"MemTotal":17179869184}`)
	case "image":
		if scenario == "image build fails" || scenario == "no emulation" && strings.Contains(args[2], "-amd64-") {
			return 1
		}
	case "build":
		fmt.Fprintln(os.Stderr, "E: Unable to locate package gcc")
		return 100
	case "images":
		fmt.Println("0a1b2c localhost/distrolab/alpine:c-arm64-000000000000\n3d4e5f <none>:<none>\n3d4e5f <none>:<none>")
	case "inspect":
		fmt.Println("true")
	case "exec":
		container, command := args[5], args[6:]
		switch {
		case slices.Equal(command, []string{"gcc", "--version"}):
			if scenario == "other compiler on alpine" && strings.HasSuffix(container, "alpine") {
				fmt.Println("gcc (Fake) 2.0")
				return 0
			}
			fmt.Println("gcc (Fake) 1.0\nmore")
		case command[0] == "cat" && os.Getenv("FAKE_BINARY") != "":
			data, err := os.ReadFile(os.Getenv("FAKE_BINARY"))
			if err != nil {
				panic(err)
			}
			os.Stdout.Write(data)
		case command[0] == "gcc" && scenario == "compile error on alpine" && strings.HasSuffix(container, "alpine"):
			fmt.Fprintln(os.Stderr, "hello.c:1:1: error: expected declaration")
			return 1
		case command[0] == "df":
			fmt.Printf("Filesystem 1024-blocks Used Available Capacity Mounted on\noverlay 1 1 %d 1%% /\n", 20<<20)
		case slices.Equal(command, []string{"cat", "/sys/fs/cgroup/memory.max"}):
			fmt.Println(2 << 30)
		case strings.HasPrefix(command[0], "/work/"):
			if scenario == "program needs a newer glibc" {
				fmt.Fprintln(os.Stderr, "/work/main: /lib/libc.so.6: version `GLIBC_2.42' not found (required by /work/main)")
				return 1
			}
			return 2 // it does not know --version
		case strings.HasPrefix(command[0], "/out/"):
			if scenario == "crash" {
				return 139
			}
			if scenario == "hang" {
				time.Sleep(time.Minute)
			}
			fmt.Println("hello")
		}
	}
	return 0
}

// setup puts the stand-in engine first on the path, creates source files in a new
// project and makes it the current directory.
func setup(t *testing.T, scenario string, files ...string) (calls func() [][]string) {
	t.Helper()
	bin, project := t.TempDir(), t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "docker"
	if strings.HasSuffix(self, ".exe") {
		name += ".exe"
	}
	if err := os.Symlink(self, filepath.Join(bin, name)); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(bin, "log")
	t.Setenv("PATH", bin)
	t.Setenv("DISTROLAB_ENGINE", "")
	t.Setenv("FAKE_LOG", log)
	t.Setenv("FAKE_SCENARIO", scenario)
	// Under -race every process sleeps for a second before it exits, and the
	// stand-in is started many times.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(project, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(project)
	return func() [][]string {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var out [][]string
		for line := range strings.Lines(string(data)) {
			var args []string
			if err := json.Unmarshal([]byte(line), &args); err != nil {
				t.Fatal(err)
			}
			out = append(out, args)
		}
		return out
	}
}

func distrolab(args ...string) (status int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	status = Main(context.Background(), args, &out, &errOut)
	return status, out.String(), errOut.String()
}

// known returns how many distributions are in the list, in the default set, and
// in the default set for the stand-in engine's architecture.
func known(t *testing.T) (all, defaults, native int) {
	t.Helper()
	list, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list.Distributions {
		all++
		if d.Default {
			defaults++
			if d.Supports("arm64") {
				native++
			}
		}
	}
	return all, defaults, native
}

func count(calls [][]string, command string) int {
	n := 0
	for _, c := range calls {
		if c[0] == command {
			n++
		}
	}
	return n
}

func TestExitStatus(t *testing.T) {
	for _, test := range []struct {
		name, scenario string
		args           []string
		want           int
		message        string
	}{
		{"all pass", "", []string{"run", "hello.c"}, 0, ""},
		{"one build fails", "compile error on alpine", []string{"run", "hello.c"}, 1, ""},
		{"program crashes", "crash", []string{"run", "hello.c"}, 1, ""},
		{"image build fails", "image build fails", []string{"run", "hello.c"}, 1, ""},
		{"no arguments", "", []string{"run"}, 2, "give a source file"},
		{"unknown flag", "", []string{"run", "--nope", "hello.c"}, 2, "unknown flag"},
		{"unknown command", "", []string{"nope"}, 2, "unknown command"},
		{"unknown distribution", "", []string{"run", "--on", "centos", "hello.c"}, 2, "unknown distribution"},
		{"unknown architecture", "", []string{"run", "--arch", "sparc", "hello.c"}, 2, "unknown architecture"},
		{"unknown format", "", []string{"run", "--format", "yaml", "hello.c"}, 2, "unknown format"},
		{"memory overflow", "", []string{"run", "--memory", "17592186044416", "hello.c"}, 2, "--memory must be"},
		{"engine goes away", "engine goes away", []string{"run", "--on", "alpine", "hello.c"}, 3, "stopped responding"},
		{"unknown engine", "", []string{"--engine", "lxc", "run", "hello.c"}, 2, "unknown engine"},
		{"missing file", "", []string{"run", "none.c"}, 2, "no such file"},
		{"engine down", "engine down", []string{"run", "hello.c"}, 3, "Cannot connect to the Docker daemon"},
		{"list, engine down", "engine down", []string{"list"}, 3, "Cannot connect to the Docker daemon"},
		{"doctor", "", []string{"doctor"}, 0, ""},
		{"doctor, no emulation", "no emulation", []string{"doctor"}, 0, ""},
		{"doctor, no images", "image build fails", []string{"doctor"}, 1, ""},
		{"doctor, engine down", "engine down", []string{"doctor"}, 3, "Cannot connect to the Docker daemon"},
		{"clean, engine down", "engine down", []string{"clean"}, 3, "Cannot connect to the Docker daemon"},
	} {
		t.Run(test.name, func(t *testing.T) {
			setup(t, test.scenario, "hello.c")
			status, stdout, stderr := distrolab(test.args...)
			if status != test.want || !strings.Contains(stderr, test.message) {
				t.Errorf("got status %d, want %d with %q\n%s%s", status, test.want, test.message, stdout, stderr)
			}
		})
	}
}

func TestMissingEngine(t *testing.T) {
	setup(t, "", "hello.c")
	t.Setenv("PATH", t.TempDir())
	status, _, stderr := distrolab("run", "hello.c")
	if status != ExitEngine || !strings.Contains(stderr, "docker is not installed; podman is not installed") {
		t.Errorf("got status %d: %s", status, stderr)
	}
}

func TestOneFailureNamesTheDistribution(t *testing.T) {
	setup(t, "compile error on alpine", "hello.c")
	_, stdout, _ := distrolab("run", "--format", "json", "hello.c")
	var got report.Report
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v in %s", err, stdout)
	}
	_, defaults, _ := known(t)
	if got.Schema != report.Schema || got.Passed || len(got.Results) != defaults || got.Engine.Arch != "arm64" {
		t.Errorf("got %+v", got)
	}
	for _, r := range got.Results {
		if r.Distribution == "arch" {
			if r.Status != report.Unavailable || r.Reason != "the image exists only for amd64" {
				t.Errorf("got %+v", r)
			}
			continue
		}
		want := report.Pass
		if r.Distribution == "alpine" {
			want = report.Fail
			if r.Run != nil || !strings.Contains(r.Build.Stderr, "expected declaration") {
				t.Errorf("got %+v", r)
			}
		}
		if r.Status != want || r.Compiler != "gcc (Fake) 1.0" || r.Emulated {
			t.Errorf("got %+v, want status %s", r, want)
		}
	}
}

func TestFailedImageBuildIsReported(t *testing.T) {
	setup(t, "image build fails", "hello.c")
	_, stdout, _ := distrolab("run", "--on", "alpine", "hello.c")
	if !strings.Contains(stdout, "alpine: could not build the image: E: Unable to locate package gcc") {
		t.Errorf("got:\n%s", stdout)
	}
}

func TestNamesReachTheEngineUnchanged(t *testing.T) {
	name := "a b;touch injected;$(id).c"
	calls := setup(t, "", name)
	if status, stdout, stderr := distrolab("run", "--on", "alpine", name, "--", "x y", ";"); status != 0 {
		t.Fatalf("got status %d\n%s%s", status, stdout, stderr)
	}
	program := "/out/a b;touch injected;$(id)"
	var commands [][]string
	for _, c := range calls() {
		if c[0] == "exec" {
			commands = append(commands, c[6:])
		}
	}
	for _, want := range [][]string{{"gcc", "-o", program, "./" + name}, {program, "x y", ";"}} {
		if !slices.ContainsFunc(commands, func(c []string) bool { return slices.Equal(c, want) }) {
			t.Errorf("%q was not run, got %q", want, commands)
		}
	}
}

func TestContainersAreIsolatedAndRemoved(t *testing.T) {
	calls := setup(t, "", "hello.c")
	if status, _, stderr := distrolab("run", "hello.c"); status != 0 {
		t.Fatal(stderr)
	}
	var started, removed []string
	for _, c := range calls() {
		switch c[0] {
		case "run":
			started = append(started, c[slices.Index(c, "--name")+1])
			line := strings.Join(c, " ")
			for _, want := range []string{
				"--rm", "--network none", "--memory 2147483648", "--pids-limit 512", "--platform linux/arm64",
				"--cap-drop ALL", "--security-opt no-new-privileges", "target=/src,readonly", "--entrypoint sleep",
			} {
				if !strings.Contains(line, want) {
					t.Errorf("missing %q in %s", want, line)
				}
			}
			// Two minutes each for the copy, the version, the build, the run and
			// the engine's own work.
			if life := c[len(c)-1]; life != "600" {
				t.Errorf("the container lives for %s seconds", life)
			}
		case "rm":
			removed = append(removed, c[2:]...)
		}
	}
	slices.Sort(started)
	slices.Sort(removed)
	if _, _, native := known(t); len(started) != native || !slices.Equal(started, removed) {
		t.Errorf("started %q, removed %q", started, removed)
	}
}

func TestEveryRunStartsItsOwnContainers(t *testing.T) {
	calls := setup(t, "", "hello.c")
	distrolab("run", "--on", "alpine", "hello.c")
	distrolab("run", "--on", "alpine", "hello.c")
	names := map[string]bool{}
	for _, c := range calls() {
		if c[0] == "run" {
			names[c[slices.Index(c, "--name")+1]] = true
		}
	}
	if len(names) != 2 {
		t.Errorf("got the containers %v", names)
	}
}

func TestTimeoutIsNotAnOrdinaryFailure(t *testing.T) {
	calls := setup(t, "hang", "hello.c")
	status, stdout, _ := distrolab("run", "--on", "alpine", "--timeout", "1s", "hello.c")
	if status != ExitFail || !strings.Contains(stdout, "the program did not finish within 1s") {
		t.Errorf("got status %d:\n%s", status, stdout)
	}
	if count(calls(), "rm") != 1 {
		t.Error("the container was not removed")
	}
}

func TestInterruptRemovesContainers(t *testing.T) {
	calls := setup(t, "hang", "hello.c")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		// Wait until the program is running on both distributions.
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if data, err := os.ReadFile(os.Getenv("FAKE_LOG")); err == nil && strings.Count(string(data), `"/out/hello"]`) == 2 {
				break
			}
		}
		cancel()
	}()
	var stdout, stderr bytes.Buffer
	begin := time.Now()
	status := Main(ctx, []string{"run", "--on", "alpine,fedora", "hello.c"}, &stdout, &stderr)
	if status != ExitInterrupted || stdout.Len() > 0 {
		t.Errorf("got status %d and output %q", status, stdout.String())
	}
	if elapsed := time.Since(begin); elapsed > 30*time.Second {
		t.Errorf("stopping took %s", elapsed)
	}
	if got := count(calls(), "rm"); got != 2 {
		t.Errorf("%d containers were removed, want 2", got)
	}
}

func TestOtherArchitectureIsMarked(t *testing.T) {
	setup(t, "", "hello.c")
	_, stdout, _ := distrolab("run", "--on", "alpine", "--arch", "amd64", "hello.c")
	if !strings.Contains(stdout, "amd64 (emulated)") {
		t.Errorf("text: %s", stdout)
	}
	_, stdout, _ = distrolab("run", "--on", "alpine", "--arch", "amd64", "--format", "json", "hello.c")
	if !strings.Contains(stdout, `"emulated": true`) {
		t.Errorf("json: %s", stdout)
	}
}

func TestOutputDirectoryIsNotOverwritten(t *testing.T) {
	setup(t, "", "hello.c")
	if err := os.MkdirAll("products/old", 0o755); err != nil {
		t.Fatal(err)
	}
	status, _, stderr := distrolab("run", "--output", "products", "hello.c")
	if status != ExitUsage || !strings.Contains(stderr, "already has files") {
		t.Errorf("got status %d: %s", status, stderr)
	}
}

func TestListWithoutAnEngineStillPrints(t *testing.T) {
	setup(t, "engine down")
	status, stdout, _ := distrolab("list")
	if status != ExitEngine || !strings.Contains(stdout, "ubuntu-24.04") || !strings.Contains(stdout, "unknown") {
		t.Errorf("got status %d:\n%s", status, stdout)
	}
}

func TestListJSON(t *testing.T) {
	setup(t, "")
	status, stdout, _ := distrolab("list", "--format", "json")
	var got struct{ Distributions []listEntry }
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || status != 0 {
		t.Fatalf("status %d, %v in %s", status, err, stdout)
	}
	if all, _, _ := known(t); len(got.Distributions) != all || len(got.Distributions[0].Ready) != 3 {
		t.Errorf("got %+v", got)
	}
	for _, d := range got.Distributions {
		if rolling := d.Name == "arch" || d.Name == "kali" || d.Name == "gentoo" || d.Name == "opensuse-tumbleweed"; rolling != (d.EndOfLife == "") {
			t.Errorf("%s: supported until %q", d.Name, d.EndOfLife)
		}
	}
}

// linuxProgram builds a small ELF file, which also works on macOS.
func linuxProgram(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	source, out := filepath.Join(dir, "main.go"), filepath.Join(dir, "main")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", out, source)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0")
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, msg)
	}
	return out
}

func TestDiff(t *testing.T) {
	program := linuxProgram(t)
	setup(t, "other compiler on alpine", "hello.c")
	t.Setenv("FAKE_BINARY", program)

	status, stdout, stderr := distrolab("diff", "hello.c")
	if status != 0 || !strings.Contains(stdout, "gcc 2.0") || strings.Contains(stdout, "exit status") {
		t.Errorf("got status %d:\n%s%s", status, stdout, stderr)
	}
	if _, stdout, _ = distrolab("diff", "--all", "hello.c"); !strings.Contains(stdout, "static, not PIE") {
		t.Errorf("--all:\n%s", stdout)
	}
	if status, _, _ = distrolab("diff", "--fail-on-difference", "hello.c"); status != ExitFail {
		t.Errorf("--fail-on-difference: got status %d", status)
	}
	writeFile(t, "distrolab.toml", "expected_differences = [\"compiler\"]\n")
	if status, stdout, _ = distrolab("diff", "--fail-on-difference", "hello.c"); status != 0 || !strings.Contains(stdout, "compiler (expected)") {
		t.Errorf("expected difference: got status %d:\n%s", status, stdout)
	}

	_, stdout, _ = distrolab("diff", "--format", "json", "hello.c")
	var got report.Report
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got.Results[0].ELF == nil || got.Results[0].ELF.Arch != "arm64" || !got.Properties[0].Differs || !got.Properties[0].Expected {
		t.Errorf("got %+v", got)
	}
}

func TestDiffNeedsAnELFFile(t *testing.T) {
	setup(t, "", "hello.c")
	status, stdout, _ := distrolab("diff", "--on", "alpine", "hello.c")
	if status != ExitFail || !strings.Contains(stdout, "/out/hello is not a readable ELF file") {
		t.Errorf("got status %d:\n%s", status, stdout)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestConfigFile(t *testing.T) {
	calls := setup(t, "", "hello.c")
	writeFile(t, "distrolab.toml", "files = [\"hello.c\"]\nprogram_args = [\"one\"]\non = [\"alpine\"]\nmemory = 256\n")
	if status, stdout, stderr := distrolab("run"); status != 0 {
		t.Fatalf("got status %d\n%s%s", status, stdout, stderr)
	}
	var started []string
	ran := false
	for _, c := range calls() {
		if c[0] == "run" {
			started = append(started, strings.Join(c, " "))
		}
		ran = ran || slices.Equal(c[max(0, len(c)-2):], []string{"/out/hello", "one"})
	}
	if len(started) != 1 || !strings.Contains(started[0], "alpine") || !strings.Contains(started[0], "--memory 268435456 ") || !ran {
		t.Errorf("got %q, program with its argument: %v", started, ran)
	}
	// The command line wins.
	if _, stdout, _ := distrolab("run", "--on", "fedora"); strings.Contains(stdout, "alpine") {
		t.Errorf("got:\n%s", stdout)
	}
}

func TestConfigErrorsAreUsageErrors(t *testing.T) {
	setup(t, "", "hello.c")
	for _, text := range []string{"nope = 1\n", "expected_differences = [\"colour\"]\n", "on = [\"centos\"]\n"} {
		writeFile(t, "distrolab.toml", text)
		if status, _, stderr := distrolab("run", "hello.c"); status != ExitUsage {
			t.Errorf("%q: got status %d: %s", text, status, stderr)
		}
	}
}

func TestOtherFormats(t *testing.T) {
	setup(t, "compile error on alpine", "hello.c")
	_, stdout, _ := distrolab("run", "--format", "markdown", "hello.c")
	if !strings.Contains(stdout, "| alpine | arm64 | fail |") || !strings.Contains(stdout, "```text\nhello.c:1:1: error") {
		t.Errorf("markdown:\n%s", stdout)
	}
	_, stdout, _ = distrolab("run", "--format", "junit", "hello.c")
	var suite struct {
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Skipped  int `xml:"skipped,attr"`
	}
	_, defaults, native := known(t)
	if err := xml.Unmarshal([]byte(stdout), &suite); err != nil || suite.Tests != defaults || suite.Failures != 1 || suite.Skipped != defaults-native {
		t.Errorf("junit: %v, %+v in\n%s", err, suite, stdout)
	}
}

func TestCheck(t *testing.T) {
	program := linuxProgram(t)
	calls := setup(t, "", "hello.c")
	status, stdout, stderr := distrolab("check", "--on", "alpine", program)
	if status != 0 || !strings.Contains(stdout, "arm64 static, not PIE") || !strings.Contains(stdout, "started, exit status 2 for --version") {
		t.Errorf("got status %d:\n%s%s", status, stdout, stderr)
	}
	mounted := false
	for _, c := range calls() {
		if c[0] == "run" {
			// The plain image is used, and only the program is mounted.
			mounted = strings.Contains(strings.Join(c, " "), "target=/src/main,readonly") && strings.Contains(strings.Join(c, " "), "alpine:base-arm64-")
		}
	}
	if !mounted {
		t.Errorf("got the calls %q", calls())
	}
	// Arguments from the user have to work.
	if status, _, _ = distrolab("check", "--on", "alpine", program, "--", "serve"); status != ExitFail {
		t.Errorf("with arguments: got status %d", status)
	}
}

func TestCheckReportsWhatTheLoaderSays(t *testing.T) {
	program := linuxProgram(t)
	setup(t, "program needs a newer glibc", "hello.c")
	status, stdout, _ := distrolab("check", "--on", "debian-stable", program)
	if status != ExitFail || !strings.Contains(stdout, "will not start: ") || !strings.Contains(stdout, "GLIBC_2.42") {
		t.Errorf("got status %d:\n%s", status, stdout)
	}
}

func TestCheckRejectsOtherFiles(t *testing.T) {
	setup(t, "", "hello.c")
	for _, args := range [][]string{{"check"}, {"check", "none"}, {"check", "hello.c"}, {"check", "hello.c", "hello.c"}} {
		if status, _, stderr := distrolab(args...); status != ExitUsage {
			t.Errorf("%q: got status %d: %s", args, status, stderr)
		}
	}
}

func TestDoctor(t *testing.T) {
	calls := setup(t, "no emulation")
	_, stdout, _ := distrolab("doctor")
	for _, want := range []string{"ok       engine", "20.0 GiB free", "the memory limit is enforced", "warning  emulation", "amd64 images do not run here"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q in:\n%s", want, stdout)
		}
	}
	if n := count(calls(), "rm"); n != 1 {
		t.Errorf("%d containers were removed, want 1", n)
	}
}

func TestCleanRemovesImagesWithoutAName(t *testing.T) {
	calls := setup(t, "")
	if status, _, stderr := distrolab("clean"); status != 0 {
		t.Fatalf("got status %d: %s", status, stderr)
	}
	want := []string{"rmi", "localhost/distrolab/alpine:c-arm64-000000000000", "3d4e5f"}
	if !slices.ContainsFunc(calls(), func(c []string) bool { return slices.Equal(c, want) }) {
		t.Errorf("%q was not called, got %q", want, calls())
	}
}
