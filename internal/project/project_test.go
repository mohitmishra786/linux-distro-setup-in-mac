package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tree creates files in a new directory and makes a directory in it current.
func tree(t *testing.T, cwd string, files ...string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(root, cwd))
	return root
}

func TestFilesUseTheRepositoryAsProject(t *testing.T) {
	root := tree(t, "src", ".git/HEAD", "include/a.h", "src/main.c", "src/util.c")
	got, err := Files(Location{}, []string{"main.c", "util.c"}, []string{"-I../include"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != root || got.Dir != "src" || got.Output != "main" {
		t.Errorf("got %+v", got)
	}
	want := []string{"gcc", "-o", "/out/main", "./main.c", "./util.c", "-I../include"}
	if cmd := got.CompileCommand("/out/main"); !slices.Equal(cmd, want) {
		t.Errorf("got %q, want %q", cmd, want)
	}
}

func TestFilesWithoutARepositoryUseTheirDirectory(t *testing.T) {
	root := tree(t, ".", "app/main.c", "other/big.bin")
	got, err := Files(Location{}, []string{"app/main.c"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != filepath.Join(root, "app") || got.Dir != "." || got.Files[0] != "./main.c" {
		t.Errorf("got %+v", got)
	}
}

func TestConfigFileMarksTheProject(t *testing.T) {
	root := tree(t, ".", ".git/HEAD", "app/distrolab.toml", "app/src/main.c")
	app := filepath.Join(root, "app")
	got, err := Files(Location{Dir: app}, []string{"src/main.c"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != app || got.Dir != "." || got.Files[0] != "./src/main.c" {
		t.Errorf("got %+v", got)
	}
}

func TestLanguages(t *testing.T) {
	tree(t, ".", "a.c", "a.cpp", "a.cc", "a.C", "a.rs", "a.go")
	for file, want := range map[string]string{
		"a.c": "gcc -o /out/a ./a.c", "a.cpp": "g++ -o /out/a ./a.cpp",
		"a.cc": "g++ -o /out/a ./a.cc", "a.C": "g++ -o /out/a ./a.C",
		"a.rs": "rustc -o /out/a ./a.rs", "a.go": "go build -o /out/a ./a.go",
	} {
		got, err := Files(Location{}, []string{file}, nil, nil)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if cmd := strings.Join(got.CompileCommand("/out/a"), " "); cmd != want {
			t.Errorf("%s: got %q, want %q", file, cmd, want)
		}
	}
}

func TestRejectedFiles(t *testing.T) {
	root := tree(t, "in", "in/a.c", "in/a.go", "in/a.rs", "in/b.rs", "in/a.txt", "out.c")
	for name, test := range map[string]struct {
		project string
		files   []string
		want    string
	}{
		"mixed languages":     {"", []string{"a.c", "a.go"}, "one language"},
		"two crate roots":     {"", []string{"a.rs", "b.rs"}, "crate root"},
		"not source":          {"", []string{"a.txt"}, "put -- before it"},
		"missing":             {"", []string{"none.c"}, "no such file"},
		"outside the project": {filepath.Join(root, "in"), []string{"../out.c"}, "outside the project"},
	} {
		_, err := Files(Location{Project: test.project}, test.files, nil, nil)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, test.want)
		}
	}
}

func TestHomeDirectoryIsNotCopied(t *testing.T) {
	root := tree(t, ".", "hello.c")
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root) // Windows
	if _, err := Files(Location{}, []string{"hello.c"}, nil, nil); err == nil || !strings.Contains(err.Error(), "--project") {
		t.Errorf("got %v", err)
	}
	if _, err := Files(Location{Project: root}, []string{"hello.c"}, nil, nil); err != nil {
		t.Errorf("naming the directory should allow it, got %v", err)
	}
}

func TestCommandToolchain(t *testing.T) {
	for file, want := range map[string]string{"Cargo.toml": "rust", "go.mod": "go", "Makefile": "c"} {
		tree(t, ".", file)
		got, err := Command(Location{}, "", []string{"make"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Language.Toolchain != want {
			t.Errorf("%s: got %s, want %s", file, got.Language.Toolchain, want)
		}
	}
	tree(t, "module/cmd/app", ".git/HEAD", "Cargo.toml", "module/go.mod", "module/cmd/app/main.go")
	if got, err := Command(Location{}, "", []string{"go", "test"}); err != nil || got.Language.Toolchain != "go" || got.Dir != "module/cmd/app" {
		t.Errorf("the nearest manifest should decide, got %+v, %v", got, err)
	}
	if _, err := Command(Location{}, "cobol", []string{"make"}); err == nil {
		t.Error("an unknown language was accepted")
	}
}
