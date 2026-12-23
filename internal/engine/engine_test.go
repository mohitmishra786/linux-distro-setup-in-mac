package engine

import (
	"encoding/csv"
	"slices"
	"strings"
	"testing"
)

func TestBindMountQuotesThePath(t *testing.T) {
	for _, path := range []string{"/plain", "/with space", "/a,b", `/quo"te`, "/semi;colon:colon"} {
		mount, err := bindMount(path, "/src")
		if err != nil {
			t.Fatal(err)
		}
		// Both engines read the value as one CSV record.
		fields, err := csv.NewReader(strings.NewReader(mount)).Read()
		if err != nil {
			t.Fatalf("%q: %v", mount, err)
		}
		want := []string{"type=bind", "source=" + path, "target=/src", "readonly"}
		if !slices.Equal(fields, want) {
			t.Errorf("got %q, want %q", fields, want)
		}
	}
}
