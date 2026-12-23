package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, Name), "timeout = \"90s\"\non = [\"alpine\"]\nstrict = true\n")
	write(t, filepath.Join(root, "src", "a.c"), "")
	write(t, filepath.Join(root, "vendor", ".git", "HEAD"), "")

	c, err := Find(filepath.Join(root, "src"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir != root || time.Duration(*c.Timeout) != 90*time.Second || !*c.Strict || c.Jobs != nil || c.On[0] != "alpine" {
		t.Errorf("got %+v", c)
	}
	// Another repository inside this one has its own settings, or none.
	if c, err = Find(filepath.Join(root, "vendor")); err != nil || c.Dir != "" {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestErrors(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"comand = [\"make\"]\n", "unknown setting comand"},
		{"files = [\"a.c\"]\ncommand = [\"make\"]\n", "not both"},
		{"timeout = \"soon\"\n", "duration"},
		{"on = \n", Name},
	} {
		path := filepath.Join(t.TempDir(), Name)
		write(t, path, test.text)
		if _, err := Read(path); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: got %v, want an error with %q", test.text, err, test.want)
		}
	}
}
