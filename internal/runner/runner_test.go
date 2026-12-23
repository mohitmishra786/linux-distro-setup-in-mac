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
