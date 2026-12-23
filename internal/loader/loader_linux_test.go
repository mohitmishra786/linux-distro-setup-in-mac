package loader

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests build a library in two versions and a program that needs the newer
// one, then check the program against made-up systems.

func gcc(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("gcc", args...)
	cmd.Dir = dir
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc %q: %v\n%s", args, err, msg)
	}
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// system maps paths on the made-up system to files on this one.
type system map[string]string

func (s system) Exists(path string) bool { return s[path] != "" }

func (s system) Open(path string) (*Object, error) {
	f, err := os.Open(s[path])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(f)
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "old.c", "int stable(void) { return 1; }\n")
	write(t, dir, "old.map", "DEMO_1.9 { global: stable; local: *; };\n")
	write(t, dir, "new.c", "int stable(void) { return 1; }\nint fresh(void) { return 2; }\n")
	write(t, dir, "new.map", "DEMO_1.9 { global: stable; local: *; };\nDEMO_1.10 { global: fresh; } DEMO_1.9;\n")
	write(t, dir, "plain.c", "int stable(void) { return 1; }\n")
	write(t, dir, "main.c", "int stable(void);\nint fresh(void);\nint main(void) { return stable() + fresh(); }\n")
	for _, v := range []string{"old", "new"} {
		gcc(t, dir, "-shared", "-fPIC", "-Wl,-soname,libdemo.so.1", "-Wl,--version-script="+v+".map", "-o", v+".so", v+".c")
	}
	gcc(t, dir, "-shared", "-fPIC", "-Wl,-soname,libdemo.so.1", "-o", "plain.so", "plain.c")
	gcc(t, dir, "-fno-stack-protector", "-o", "main", "main.c", "./new.so")

	f, err := os.Open(filepath.Join(dir, "main"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	program, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	libc, err := exec.Command("gcc", "-print-file-name=libc.so.6").Output()
	if err != nil {
		t.Fatal(err)
	}
	// libc needs the loader as a library too.
	with := func(library string) system {
		s := system{
			program.interpreter: program.interpreter,
			"/lib/libc.so.6":    strings.TrimSpace(string(libc)),
			"/lib/" + filepath.Base(program.interpreter): program.interpreter,
		}
		if library != "" {
			s["/lib/libdemo.so.1"] = filepath.Join(dir, library)
		}
		return s
	}

	for _, test := range []struct {
		name string
		sys  system
		want []string
	}{
		{"complete", with("new.so"), nil},
		{"old library", with("old.so"), []string{"libdemo.so.1 has no version DEMO_1.10, the newest is DEMO_1.9. It is needed for fresh"}},
		{"no versions", with("plain.so"), []string{"no library defines the symbol fresh"}},
		{"no library", with(""), []string{"the library libdemo.so.1 is not in the base image"}},
		{"no loader", system{}, []string{"the dynamic loader " + program.interpreter + " does not exist"}},
	} {
		missing, err := Check(program, test.sys, []string{"/lib"})
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		var got []string
		for _, m := range missing {
			got = append(got, m.String())
		}
		if strings.Join(got, "\n") != strings.Join(test.want, "\n") {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}

	broken := with("main.c")
	if _, err := Check(program, broken, []string{"/lib"}); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("a damaged library gave %v", err)
	}
}

func TestStaticProgramNeedsNothing(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "main.c", "int main(void) { return 0; }\n")
	gcc(t, dir, "-static", "-o", "main", "main.c")
	f, err := os.Open(filepath.Join(dir, "main"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	program, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	if missing, err := Check(program, system{}, nil); err != nil || len(missing) > 0 {
		t.Errorf("got %v, %v", missing, err)
	}
}
