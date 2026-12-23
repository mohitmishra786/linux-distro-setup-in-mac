package runner

import (
	"strings"
	"testing"
)

func TestJobs(t *testing.T) {
	const gib = 1 << 30
	for _, test := range []struct {
		cpus              int
		engine, container int64
		want              int
	}{
		{10, 12 * gib, 2 * gib, 6},
		{4, 16 * gib, 2 * gib, 4},
		{8, 1 * gib, 2 * gib, 1},
	} {
		if got := Jobs(test.cpus, test.engine, test.container); got != test.want {
			t.Errorf("Jobs(%d, %d, %d) = %d, want %d", test.cpus, test.engine, test.container, got, test.want)
		}
	}
}

func TestLimitedBufferDropsTheRest(t *testing.T) {
	var b limitedBuffer
	chunk := strings.Repeat("x", 300_000)
	for range 10 {
		if n, err := b.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write returned %d, %v", n, err)
		}
	}
	if b.Len() != outputLimit || !b.truncated {
		t.Errorf("kept %d bytes, truncated %v", b.Len(), b.truncated)
	}
}

func TestFreeSpace(t *testing.T) {
	out := "Filesystem           1024-blocks    Used Available Capacity Mounted on\noverlay              61202244  1234567  20971520   7% /\n"
	if got, ok := freeSpace(out); !ok || got != 20<<30 {
		t.Errorf("got %d, %v", got, ok)
	}
	for _, bad := range []string{"", "df: no such file"} {
		if _, ok := freeSpace(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestMemoryFinding(t *testing.T) {
	if f := memoryFinding(1*gib, 2*gib, 1); f.Status != CheckWarning || f.Fix == "" {
		t.Errorf("got %+v", f)
	}
	if f := memoryFinding(12*gib, 2*gib, 6); f.Status != CheckOK {
		t.Errorf("got %+v", f)
	}
}
