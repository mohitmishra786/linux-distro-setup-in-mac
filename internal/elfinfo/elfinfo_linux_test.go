package elfinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// These tests compile small programs with the machine's own GCC, so that the
// reader is checked against what a real linker writes.

const program = `#include <stdio.h>
#include <string.h>

int main(int argc, char **argv) {
    char text[64];
    strcpy(text, argv[argc - 1]);
    printf("%s\n", text);
    return 0;
}
`

func build(t *testing.T, flags ...string) *Info {
	t.Helper()
	dir := t.TempDir()
	source, out := filepath.Join(dir, "a.c"), filepath.Join(dir, "a")
	if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-w", "-o", out, source}, flags...)
	if msg, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Fatalf("gcc %q: %v\n%s", args, err, msg)
	}
	info, err := ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestType(t *testing.T) {
	for flags, want := range map[string]string{
		"-fPIE -pie":          "PIE",
		"-fno-pie -no-pie":    "not PIE",
		"-fno-pie -static":    "static, not PIE",
		"-fPIE -static-pie":   "static PIE",
		"-fPIC -shared":       "shared library",
		"-c -fno-pie -no-pie": "object file",
	} {
		info := build(t, strings.Fields(flags)...)
		if info.Type != want {
			t.Errorf("%s: got %q, want %q", flags, info.Type, want)
		}
		if info.Arch != runtime.GOARCH {
			t.Errorf("%s: got the architecture %q", flags, info.Arch)
		}
	}
}

func TestBindingAndRELRO(t *testing.T) {
	for flags, want := range map[string]struct {
		now   bool
		relro string
	}{
		"-Wl,-z,now,-z,relro":    {true, "full"},
		"-Wl,-z,lazy,-z,relro":   {false, "partial"},
		"-Wl,-z,lazy,-z,norelro": {false, "none"},
	} {
		info := build(t, flags)
		if info.BindNow != want.now || info.RELRO != want.relro {
			t.Errorf("%s: got %v and %q", flags, info.BindNow, info.RELRO)
		}
	}
}

func TestStackProtector(t *testing.T) {
	if !build(t, "-fstack-protector-all").StackProtector {
		t.Error("-fstack-protector-all was not seen")
	}
	if build(t, "-fno-stack-protector").StackProtector {
		t.Error("a stack protector was seen with -fno-stack-protector")
	}
}

func TestFortify(t *testing.T) {
	if got := build(t, "-O2", "-U_FORTIFY_SOURCE", "-D_FORTIFY_SOURCE=2").Fortified; !slices.Contains(got, "__strcpy_chk") {
		t.Errorf("got %q", got)
	}
	if got := build(t, "-O2", "-U_FORTIFY_SOURCE").Fortified; len(got) > 0 {
		t.Errorf("got %q without _FORTIFY_SOURCE", got)
	}
}

func TestBranchProtection(t *testing.T) {
	// The mark survives only when every linked file has it, and the C library's
	// startup files on some systems do not. An object file has no such partner.
	flag, want := "-fcf-protection=full", []string{"IBT", "SHSTK"}
	if runtime.GOARCH == "arm64" {
		flag, want = "-mbranch-protection=standard", []string{"BTI", "PAC"}
	}
	if got := build(t, "-c", flag).BranchProtection; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := build(t, "-c", strings.Split(flag, "=")[0]+"=none").BranchProtection; len(got) > 0 {
		t.Errorf("got %q without protection", got)
	}
}

func TestBuildID(t *testing.T) {
	if got := build(t, "-Wl,--build-id=0x0123abcd").BuildID; got != "0123abcd" {
		t.Errorf("got %q", got)
	}
	if got := build(t, "-Wl,--build-id=none").BuildID; got != "" {
		t.Errorf("got %q", got)
	}
}

func TestLibrariesAndGlibc(t *testing.T) {
	// On Arm the stack protector takes its guard value from the loader, which
	// would then be a second library.
	info := build(t, "-fno-stack-protector")
	if !slices.Equal(info.Libraries, []string{"libc.so.6"}) || info.LibC() != "glibc" {
		t.Errorf("got %q and %q", info.Libraries, info.LibC())
	}
	// __libc_start_main got a new version in glibc 2.34.
	if CompareVersions(info.Glibc, "2.34") < 0 {
		t.Errorf("got glibc %q", info.Glibc)
	}
	if info.Sections[".text"] == 0 || info.Interpreter == "" {
		t.Errorf("got %+v", info)
	}
}
