// Package loader works out what a program would miss on another system, the way
// the dynamic loader looks for it: the loader itself, then the libraries, then
// the symbol versions and the symbols.
package loader

import (
	"debug/elf"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/mohitmishra786/distrolab/internal/elfinfo"
)

// Kinds of things that can be missing.
const (
	Interpreter = "loader"
	Library     = "library"
	Version     = "version"
	Symbol      = "symbol"
)

// Missing is one thing a program needs and a system does not have.
type Missing struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Library  string   `json:"library,omitempty"`   // the library that lacks the version
	NeededBy string   `json:"needed_by,omitempty"` // a library, when it is not the program itself
	Newest   string   `json:"newest,omitempty"`    // the newest version of the same kind that exists
	Symbols  []string `json:"symbols,omitempty"`   // the symbols that need the version
}

func (m Missing) String() string {
	var s string
	switch m.Kind {
	case Interpreter:
		s = fmt.Sprintf("the dynamic loader %s does not exist", m.Name)
	case Library:
		s = fmt.Sprintf("the library %s is not in the base image", m.Name)
	case Version:
		s = fmt.Sprintf("%s has no version %s", m.Library, m.Name)
		if m.Newest != "" {
			s += fmt.Sprintf(", the newest is %s", m.Newest)
		}
		if len(m.Symbols) > 0 {
			s += fmt.Sprintf(". It is needed for %s", strings.Join(m.Symbols, ", "))
		}
	case Symbol:
		s = fmt.Sprintf("no library defines the symbol %s", m.Name)
	}
	if m.NeededBy != "" {
		s += fmt.Sprintf(" (needed by %s)", m.NeededBy)
	}
	return s
}

// Object is what matters to the loader in one ELF file.
type Object struct {
	interpreter string
	libraries   []string
	searchPath  []string
	needs       []need
	undefined   []elf.Symbol
	defined     map[string][]string // the versions of each symbol, "" without one
	versions    []string
}

type need struct{ library, version string }

// Read reads a program or a library.
func Read(r io.ReaderAt) (o *Object, err error) {
	f, err := elf.NewFile(r)
	if err != nil {
		return nil, err
	}
	defer func() {
		if p := recover(); p != nil {
			o, err = nil, fmt.Errorf("damaged ELF file: %v", p)
		}
	}()
	o = &Object{interpreter: elfinfo.Interpreter(f), defined: map[string][]string{}}
	// A static program has none of the following, so errors only mean that
	// there is nothing to read.
	if libs, err := f.ImportedLibraries(); err == nil {
		o.libraries = libs
	}
	for _, tag := range []elf.DynTag{elf.DT_RPATH, elf.DT_RUNPATH} {
		if paths, err := f.DynString(tag); err == nil {
			for _, p := range paths {
				o.searchPath = append(o.searchPath, strings.Split(p, ":")...)
			}
		}
	}
	if needs, err := f.DynamicVersionNeeds(); err == nil {
		for _, n := range needs {
			for _, v := range n.Needs {
				if v.Flags&elf.VER_FLG_WEAK == 0 {
					o.needs = append(o.needs, need{n.Name, v.Dep})
				}
			}
		}
	}
	if versions, err := f.DynamicVersions(); err == nil {
		for _, v := range versions {
			o.versions = append(o.versions, v.Name)
		}
	}
	symbols, err := f.DynamicSymbols()
	if err != nil {
		return o, nil
	}
	for _, s := range symbols {
		switch {
		case s.Section != elf.SHN_UNDEF:
			o.defined[s.Name] = append(o.defined[s.Name], s.Version)
		case elf.ST_BIND(s.Info) == elf.STB_GLOBAL:
			o.undefined = append(o.undefined, s)
		}
	}
	return o, nil
}

// System gives access to the files of the system to check.
type System interface {
	// Exists reports whether there is a file at an absolute path.
	Exists(path string) bool
	// Open reads the ELF file at an absolute path.
	Open(path string) (*Object, error)
}

// Directories are searched for libraries on every distribution. They cover the
// layouts of Debian, Fedora, Arch and musl.
func Directories(arch string) []string {
	triplet := map[string]string{"amd64": "x86_64-linux-gnu", "arm64": "aarch64-linux-gnu"}[arch]
	return []string{
		"/lib/" + triplet, "/usr/lib/" + triplet,
		"/lib64", "/usr/lib64", "/lib", "/usr/lib", "/usr/local/lib",
	}
}

type loaded struct {
	name   string
	object *Object
}

// Check returns what the program misses on the system.
func Check(program *Object, sys System, directories []string) ([]Missing, error) {
	if program.interpreter == "" {
		return nil, nil
	}
	if !sys.Exists(program.interpreter) {
		// Nothing gets loaded, so the rest does not matter.
		return []Missing{{Kind: Interpreter, Name: program.interpreter}}, nil
	}

	var missing []Missing
	objects := []loaded{{"", program}}
	seen := map[string]bool{}
	for i := 0; i < len(objects); i++ {
		from := objects[i]
		for _, name := range from.object.libraries {
			if seen[name] {
				continue
			}
			seen[name] = true
			file := find(name, from.object, sys, directories)
			if file == "" {
				missing = append(missing, Missing{Kind: Library, Name: name, NeededBy: from.name})
				continue
			}
			o, err := sys.Open(file)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			objects = append(objects, loaded{name, o})
		}
	}
	complete := len(missing) == 0
	for _, o := range objects {
		missing = append(missing, missingVersions(o, objects)...)
	}
	// With a library missing, its symbols would all be listed as well.
	if complete {
		missing = append(missing, missingSymbols(program, objects, missing)...)
	}
	return missing, nil
}

func find(name string, from *Object, sys System, directories []string) string {
	if strings.Contains(name, "/") {
		if path.IsAbs(name) && sys.Exists(name) {
			return name
		}
		return ""
	}
	for _, dir := range slices.Concat(from.searchPath, directories) {
		// $ORIGIN is the directory of the file itself. Only the program was
		// given, so there is nothing next to it.
		if path.IsAbs(dir) && sys.Exists(path.Join(dir, name)) {
			return path.Join(dir, name)
		}
	}
	return ""
}

func missingVersions(from loaded, objects []loaded) []Missing {
	var missing []Missing
	for _, n := range from.object.needs {
		i := slices.IndexFunc(objects, func(o loaded) bool { return o.name == n.library })
		if i < 0 {
			continue // the library is missing altogether
		}
		// The loaders accept a library without any versions.
		have := objects[i].object.versions
		if len(have) == 0 || slices.Contains(have, n.version) {
			continue
		}
		m := Missing{Kind: Version, Name: n.version, Library: n.library, NeededBy: from.name, Newest: newest(have, n.version)}
		for _, s := range from.object.undefined {
			if s.Library == n.library && s.Version == n.version {
				m.Symbols = append(m.Symbols, s.Name)
			}
		}
		missing = append(missing, m)
	}
	return missing
}

// newest returns the highest version with the same prefix, such as GLIBC_.
func newest(have []string, wanted string) string {
	prefix := wanted[:strings.LastIndex(wanted, "_")+1]
	best := ""
	for _, v := range have {
		number, ok := strings.CutPrefix(v, prefix)
		if ok && elfinfo.CompareVersions(number, strings.TrimPrefix(best, prefix)) > 0 {
			best = v
		}
	}
	return best
}

func missingSymbols(program *Object, objects []loaded, versions []Missing) []Missing {
	var missing []Missing
	for _, s := range program.undefined {
		reported := slices.ContainsFunc(versions, func(m Missing) bool {
			return m.Kind == Version && m.NeededBy == "" && m.Name == s.Version
		})
		if reported {
			continue
		}
		defined := slices.ContainsFunc(objects, func(o loaded) bool {
			have, ok := o.object.defined[s.Name]
			return ok && (s.Version == "" || len(o.object.versions) == 0 || slices.Contains(have, s.Version))
		})
		if !defined {
			missing = append(missing, Missing{Kind: Symbol, Name: s.Name})
		}
	}
	return missing
}
