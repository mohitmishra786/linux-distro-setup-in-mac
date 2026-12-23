package elfinfo

import (
	"bytes"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	for _, test := range []struct {
		a, b string
		want int
	}{
		{"2.34", "2.9", 1}, {"2.9", "2.34", -1}, {"2.34", "2.34", 0},
		{"2.2.5", "2.2", 1}, {"PRIVATE", "2.2.5", -1}, {"2.17", "", 1},
	} {
		if got := CompareVersions(test.a, test.b); got != test.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
		}
	}
}

func TestNotELF(t *testing.T) {
	for _, data := range []string{"", "#!/bin/sh\n", "\x7fELF", "\x7fELF\x02\x01\x01" + string(make([]byte, 60))} {
		if info, err := Read(bytes.NewReader([]byte(data))); err == nil {
			t.Errorf("%q was read as %+v", data, info)
		}
	}
}

func TestLibC(t *testing.T) {
	for path, want := range map[string]string{
		"/lib/ld-musl-aarch64.so.1": "musl", "/lib64/ld-linux-x86-64.so.2": "glibc", "": "static",
	} {
		if got := (&Info{Interpreter: path}).LibC(); got != want {
			t.Errorf("%q: got %q, want %q", path, got, want)
		}
	}
}
