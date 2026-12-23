// Package config reads distrolab.toml, the optional file with a project's own
// settings.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

// Name is the file name.
const Name = "distrolab.toml"

// Config is the content of distrolab.toml. A pointer is nil when the file does
// not set the value.
type Config struct {
	Dir string `toml:"-"` // where the file is, empty when there is none

	// What to run: files or a command.
	Files        []string `toml:"files"`
	CompilerArgs []string `toml:"compiler_args"`
	ProgramArgs  []string `toml:"program_args"`
	Command      []string `toml:"command"`
	Lang         string   `toml:"lang"`
	Binary       string   `toml:"binary"`
	Project      string   `toml:"project"`

	// Where and how to run it.
	On      []string  `toml:"on"`
	Arch    string    `toml:"arch"`
	Jobs    *int      `toml:"jobs"`
	Timeout *Duration `toml:"timeout"`
	Memory  *int64    `toml:"memory"`
	PIDs    *int      `toml:"pids"`
	Network *bool     `toml:"network"`
	Strict  *bool     `toml:"strict"`

	ExpectedDifferences []string `toml:"expected_differences"`
}

// Duration is a time such as "90s" or "5m".
type Duration time.Duration

// UnmarshalText reads a duration.
func (d *Duration) UnmarshalText(text []byte) error {
	v, err := time.ParseDuration(string(text))
	*d = Duration(v)
	return err
}

// Find reads the nearest distrolab.toml in dir or a parent of it. The search
// ends at the top of a Git repository. Without a file the result is empty.
func Find(dir string) (*Config, error) {
	for {
		c, err := Read(filepath.Join(dir, Name))
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			return c, err
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || dir == filepath.Dir(dir) {
			return &Config{}, nil
		}
		dir = filepath.Dir(dir)
	}
}

// Read reads one file.
func Read(path string) (*Config, error) {
	c := Config{Dir: filepath.Dir(path)}
	meta, err := toml.DecodeFile(path, &c)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return nil, fmt.Errorf("%s: unknown setting %s", path, unknown[0])
	}
	if len(c.Files) > 0 && len(c.Command) > 0 {
		return nil, fmt.Errorf("%s: set files or command, not both", path)
	}
	return &c, nil
}
