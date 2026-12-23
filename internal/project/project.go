// Package project works out what a run needs from the host: which directory to
// copy, which language the files are in, and how to compile them.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/mohitmishra786/distrolab/internal/config"
)

// Language is a language DistroLab can compile.
type Language struct {
	Name      string
	Toolchain string // key under toolchains in the distribution list
	version   []string
	compile   []string // up to and including the output flag
	extension []string
}

var languages = []Language{
	{Name: "c", Toolchain: "c", version: []string{"gcc", "--version"}, compile: []string{"gcc", "-o"}, extension: []string{".c"}},
	{Name: "c++", Toolchain: "c", version: []string{"g++", "--version"}, compile: []string{"g++", "-o"}, extension: []string{".cc", ".cpp", ".cxx", ".c++", ".C"}},
	{Name: "rust", Toolchain: "rust", version: []string{"rustc", "--version"}, compile: []string{"rustc", "-o"}, extension: []string{".rs"}},
	{Name: "go", Toolchain: "go", version: []string{"go", "version"}, compile: []string{"go", "build", "-o"}, extension: []string{".go"}},
}

// VersionCommand prints the compiler's version on its first line.
func (l Language) VersionCommand() []string { return l.version }

// Target is what to build and run, with paths as they appear in the container.
type Target struct {
	Root     string // host directory that is copied
	Dir      string // working directory relative to Root, with slashes
	Language Language

	Files        []string // relative to Dir, empty for a command
	Output       string   // name of the program that is built
	CompilerArgs []string
	ProgramArgs  []string

	Command []string // set instead of Files
}

// CompileCommand is the compiler call that writes the program to path.
func (t *Target) CompileCommand(path string) []string {
	args := append([]string{}, t.Language.compile...)
	args = append(args, path)
	if t.Language.Name == "go" {
		// go build takes its flags before the files.
		return append(append(args, t.CompilerArgs...), t.Files...)
	}
	// Libraries such as -lm have to follow the files that use them.
	return append(append(args, t.Files...), t.CompilerArgs...)
}

// Location says where a run starts from.
type Location struct {
	Dir     string // paths are relative to this, empty for the current directory
	Project string // directory to copy, empty to look for it
}

// Files describes a run that compiles source files.
func Files(from Location, files, compilerArgs, programArgs []string) (*Target, error) {
	cwd, err := from.dir()
	if err != nil {
		return nil, err
	}
	var lang Language
	paths := make([]string, len(files))
	for i, file := range files {
		l, err := languageOf(file)
		if err != nil {
			return nil, err
		}
		if i > 0 && l.Name != lang.Name {
			return nil, fmt.Errorf("%s is %s and %s is %s, compile one language at a time", files[0], lang.Name, file, l.Name)
		}
		lang = l
		if paths[i], err = sourcePath(cwd, file); err != nil {
			return nil, err
		}
	}
	if lang.Name == "rust" && len(files) > 1 {
		return nil, errors.New("rustc takes one file, the crate root. Give only that file and load the others with mod")
	}
	root, err := findRoot(from.Project, filepath.Dir(paths[0]))
	if err != nil {
		return nil, err
	}
	t := &Target{Root: root, Dir: ".", Language: lang, CompilerArgs: compilerArgs, ProgramArgs: programArgs}
	base := root
	if dir, ok := within(root, cwd); ok {
		t.Dir, base = filepath.ToSlash(dir), cwd
	}
	for i, path := range paths {
		if _, ok := within(root, path); !ok {
			return nil, fmt.Errorf("%s is outside the project directory %s, choose another with --project", files[i], root)
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil, err
		}
		// The ./ keeps a name that starts with a dash from looking like a flag.
		t.Files = append(t.Files, "./"+filepath.ToSlash(rel))
	}
	name := filepath.Base(paths[0])
	t.Output = strings.TrimSuffix(name, filepath.Ext(name))
	return t, nil
}

// Command describes a run that executes a command in a copy of the project.
// language may be empty, then it follows from the files in the project.
func Command(from Location, language string, command []string) (*Target, error) {
	cwd, err := from.dir()
	if err != nil {
		return nil, err
	}
	root, err := findRoot(from.Project, cwd)
	if err != nil {
		return nil, err
	}
	t := &Target{Root: root, Dir: ".", Command: command}
	if dir, ok := within(root, cwd); ok {
		t.Dir = filepath.ToSlash(dir)
	}
	if language == "" {
		language = languageOfProject(root, filepath.Join(root, filepath.FromSlash(t.Dir)))
	}
	for _, l := range languages {
		if l.Name == language {
			t.Language = l
			return t, nil
		}
	}
	return nil, fmt.Errorf("unknown language %q (known: c, c++, rust, go)", language)
}

// languageOfProject looks for a manifest in dir and then in each parent up to
// root. The nearest one decides.
func languageOfProject(root, dir string) string {
	for {
		switch {
		case exists(filepath.Join(dir, "Cargo.toml")):
			return "rust"
		case exists(filepath.Join(dir, "go.mod")):
			return "go"
		case dir == root || dir == filepath.Dir(dir):
			return "c"
		}
		dir = filepath.Dir(dir)
	}
}

func languageOf(file string) (Language, error) {
	ext := filepath.Ext(file)
	for _, l := range languages {
		for _, e := range l.extension {
			if e == ext {
				return l, nil
			}
		}
	}
	return Language{}, fmt.Errorf("%s is not a C, C++, Rust or Go source file. To run a command, put -- before it: distrolab run -- make test", file)
}

func (l Location) dir() (string, error) {
	dir := l.Dir
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = cwd
	}
	return filepath.EvalSymlinks(dir)
}

// sourcePath resolves symbolic links in the directory part, so that the path can
// be compared with the project directory.
func sourcePath(cwd, file string) (string, error) {
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: no such file", path)
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", file)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(path)), nil
}

// findRoot picks the directory to copy: the one the user named, or the nearest
// parent of start that has a distrolab.toml or is the top of a Git repository, or
// start itself.
func findRoot(named, start string) (string, error) {
	root := start
	if named != "" {
		abs, err := filepath.Abs(named)
		if err != nil {
			return "", err
		}
		if root, err = filepath.EvalSymlinks(abs); err != nil {
			return "", err
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s is not a directory", named)
		}
		return root, nil
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		if exists(filepath.Join(dir, ".git")) || exists(filepath.Join(dir, config.Name)) {
			root = dir
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	home, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("cannot tell whether %s is your home directory, name the project with --project: %w", root, err)
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	if root == home || root == filepath.Dir(root) {
		return "", fmt.Errorf("the whole of %s would be copied into every container. Move the program into its own directory, or name one with --project", root)
	}
	return root, nil
}

// homeDir also works when HOME is not set.
func homeDir() (string, error) {
	if home, err := os.UserHomeDir(); err == nil {
		return home, nil
	}
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}

// within returns path relative to root when it is inside root.
func within(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
