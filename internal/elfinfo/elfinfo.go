// Package elfinfo reads the properties of an ELF file that depend on the
// distribution that built it.
package elfinfo

import (
	"bytes"
	"cmp"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Info holds the properties of one ELF file.
type Info struct {
	Arch             string            `json:"arch"` // amd64, arm64 or the ELF machine name
	Type             string            `json:"type"`
	Interpreter      string            `json:"interpreter,omitempty"`
	Libraries        []string          `json:"libraries"`
	Glibc            string            `json:"glibc,omitempty"` // highest GLIBC_ symbol version it needs
	RELRO            string            `json:"relro"`           // full, partial or none
	BindNow          bool              `json:"bind_now"`
	StackProtector   bool              `json:"stack_protector"`
	Fortified        []string          `json:"fortified"`         // checked functions it calls, such as __printf_chk
	BranchProtection []string          `json:"branch_protection"` // IBT and SHSTK, or BTI and PAC
	BuildID          string            `json:"build_id,omitempty"`
	Sections         map[string]uint64 `json:"sections"` // size in bytes
}

// Sections lists the sections whose size is recorded.
var Sections = []string{".text", ".rodata", ".data", ".bss", ".eh_frame"}

// ReadFile reads the properties of the file at path.
func ReadFile(path string) (*Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(f)
}

// Read reads the properties of an ELF file.
func Read(r io.ReaderAt) (info *Info, err error) {
	f, err := elf.NewFile(r)
	if err != nil {
		return nil, err
	}
	// The file may come from anywhere, and debug/elf does not promise to
	// survive every damaged file.
	defer func() {
		if p := recover(); p != nil {
			info, err = nil, fmt.Errorf("damaged ELF file: %v", p)
		}
	}()

	info = &Info{
		Arch:             Arch(f.Machine),
		Interpreter:      Interpreter(f),
		Libraries:        []string{},
		RELRO:            "none",
		Fortified:        []string{},
		BranchProtection: []string{},
		Sections:         map[string]uint64{},
	}
	// The dynamic section is missing from a static file, so errors are normal.
	if libs, err := f.ImportedLibraries(); err == nil {
		info.Libraries = append(info.Libraries, libs...)
	}
	info.BindNow = hasFlag(f, elf.DT_FLAGS, uint64(elf.DF_BIND_NOW)) ||
		hasFlag(f, elf.DT_FLAGS_1, uint64(elf.DF_1_NOW))
	if v, err := f.DynValue(elf.DT_BIND_NOW); err == nil && len(v) > 0 {
		info.BindNow = true
	}
	info.Type = fileType(f, info.Interpreter)
	for _, p := range f.Progs {
		if p.Type == elf.PT_GNU_RELRO {
			info.RELRO = "partial"
			if info.BindNow {
				info.RELRO = "full"
			}
		}
	}
	readSymbols(f, info)
	for _, s := range f.Sections {
		if slices.Contains(Sections, s.Name) {
			info.Sections[s.Name] = s.Size
		}
		if s.Type == elf.SHT_NOTE {
			readNotes(f, s, info)
		}
	}
	return info, nil
}

// Arch names a machine the way Go and the container engines do.
func Arch(m elf.Machine) string {
	switch m {
	case elf.EM_X86_64:
		return "amd64"
	case elf.EM_AARCH64:
		return "arm64"
	}
	return m.String()
}

// Interpreter returns the path of the dynamic loader, or "" for a static file.
func Interpreter(f *elf.File) string {
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(p.Open(), 4096))
		if err != nil {
			return ""
		}
		path, _, _ := bytes.Cut(data, []byte{0})
		return string(path)
	}
	return ""
}

func hasFlag(f *elf.File, tag elf.DynTag, flag uint64) bool {
	values, err := f.DynValue(tag)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(values, func(v uint64) bool { return v&flag != 0 })
}

func fileType(f *elf.File, interpreter string) string {
	switch f.Type {
	case elf.ET_EXEC:
		if interpreter == "" {
			return "static, not PIE"
		}
		return "not PIE"
	case elf.ET_DYN:
		pie := hasFlag(f, elf.DT_FLAGS_1, uint64(elf.DF_1_PIE))
		switch {
		case interpreter != "":
			return "PIE"
		case pie:
			return "static PIE"
		}
		return "shared library"
	case elf.ET_REL:
		return "object file"
	}
	return f.Type.String()
}

// fortified matches the checked functions of glibc. __stack_chk_fail belongs to
// the stack protector and does not end in _chk.
var fortified = regexp.MustCompile(`^__\w+_chk$`)

func readSymbols(f *elf.File, info *Info) {
	dynamic, err := f.DynamicSymbols()
	if err != nil {
		dynamic = nil
	}
	for _, s := range dynamic {
		if s.Section != elf.SHN_UNDEF {
			continue
		}
		if fortified.MatchString(s.Name) {
			info.Fortified = append(info.Fortified, s.Name)
		}
		if v, ok := strings.CutPrefix(s.Version, "GLIBC_"); ok && CompareVersions(v, info.Glibc) > 0 {
			info.Glibc = v
		}
	}
	slices.Sort(info.Fortified)
	static, err := f.Symbols()
	if err != nil {
		static = nil
	}
	for _, s := range slices.Concat(dynamic, static) {
		if s.Name == "__stack_chk_fail" || s.Name == "__stack_chk_fail_local" {
			info.StackProtector = true
		}
	}
}

// CompareVersions orders dotted versions such as 2.9 and 2.34. Anything that is
// not a version, such as the PRIVATE in GLIBC_PRIVATE, comes before all others.
func CompareVersions(a, b string) int { return slices.Compare(version(a), version(b)) }

func version(s string) []int {
	var out []int
	for part := range strings.SplitSeq(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

const (
	noteBuildID  = 3 // NT_GNU_BUILD_ID
	noteProperty = 5 // NT_GNU_PROPERTY_TYPE_0

	propertyAArch64 = 0xc0000000 // GNU_PROPERTY_AARCH64_FEATURE_1_AND
	propertyX86     = 0xc0000002 // GNU_PROPERTY_X86_FEATURE_1_AND
)

// readNotes reads the build ID and the branch protection from a note section.
// The layout is a header of three words, the name and the description, the last
// two padded to four bytes.
func readNotes(f *elf.File, s *elf.Section, info *Info) {
	data, err := s.Data()
	if err != nil {
		return
	}
	for len(data) >= 12 {
		nameSize := int(f.ByteOrder.Uint32(data))
		descSize := int(f.ByteOrder.Uint32(data[4:]))
		kind := f.ByteOrder.Uint32(data[8:])
		descStart := 12 + align(nameSize, 4)
		if nameSize < 0 || descSize < 0 || descStart > len(data) || descSize > len(data)-descStart {
			return
		}
		name := string(bytes.TrimRight(data[12:12+nameSize], "\x00"))
		desc := data[descStart : descStart+descSize]
		if name == "GNU" {
			switch kind {
			case noteBuildID:
				info.BuildID = hex.EncodeToString(desc)
			case noteProperty:
				readProperties(f.ByteOrder, f.Class, desc, info)
			}
		}
		data = data[min(len(data), descStart+align(descSize, 4)):]
	}
}

func readProperties(order binary.ByteOrder, class elf.Class, desc []byte, info *Info) {
	padding := 4
	if class == elf.ELFCLASS64 {
		padding = 8
	}
	for len(desc) >= 8 {
		kind, size := order.Uint32(desc), int(order.Uint32(desc[4:]))
		if size < 0 || size > len(desc)-8 {
			return
		}
		if size >= 4 {
			bits := order.Uint32(desc[8:])
			var names []string
			switch kind {
			case propertyX86:
				names = []string{"IBT", "SHSTK"}
			case propertyAArch64:
				names = []string{"BTI", "PAC"}
			}
			for i, name := range names {
				if bits&(1<<i) != 0 {
					info.BranchProtection = append(info.BranchProtection, name)
				}
			}
		}
		desc = desc[min(len(desc), 8+align(size, padding)):]
	}
}

func align(n, to int) int { return (n + to - 1) / to * to }

// LibC names the C library, judged by the dynamic loader.
func (i *Info) LibC() string {
	switch {
	case i.Interpreter == "":
		return "static"
	case strings.Contains(i.Interpreter, "ld-musl"):
		return "musl"
	case strings.Contains(i.Interpreter, "ld-linux"):
		return "glibc"
	}
	return cmp.Or(i.Interpreter, "unknown")
}
