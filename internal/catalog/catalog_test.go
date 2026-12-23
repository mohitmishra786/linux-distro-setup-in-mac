package catalog

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEntriesAreComplete(t *testing.T) {
	digest := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	seen := map[string]bool{}
	for _, d := range load(t).Distributions {
		if seen[d.Name] {
			t.Errorf("%s is listed twice", d.Name)
		}
		seen[d.Name] = true
		if d.Title == "" || d.Image == "" || d.Tag == "" || d.PackageManager == "" {
			t.Errorf("%s has an empty field: %+v", d.Name, d)
		}
		if d.EndOfLife.IsZero() != d.Rolling {
			t.Errorf("%s needs either an end of life or rolling = true", d.Name)
		}
		if !digest.MatchString(d.Digest) {
			t.Errorf("%s has the digest %q", d.Name, d.Digest)
		}
		if len(d.Toolchains) > 0 && !strings.Contains(d.Install, "{packages}") {
			t.Errorf("%s has an install command without {packages}", d.Name)
		}
		// The old Gentoo setup hid its errors this way.
		if strings.Contains(d.Install, "||") {
			t.Errorf("%s has an install command that can hide an error: %s", d.Name, d.Install)
		}
		if len(d.Architectures) == 0 {
			t.Errorf("%s has no architectures", d.Name)
		}
		for _, a := range d.Architectures {
			if a != "amd64" && a != "arm64" {
				t.Errorf("%s has the architecture %q", d.Name, a)
			}
		}
		for name := range d.Toolchains {
			if !slices.Contains([]string{"c", "rust", "go"}, name) {
				t.Errorf("%s has the unknown toolchain %q", d.Name, name)
			}
		}
		if !d.Provides("c") {
			t.Errorf("%s has no C toolchain", d.Name)
		}
	}
}

// This test starts to fail when a distribution in the default set goes out of
// support. Replace the distribution then.
func TestDefaultsAreSupported(t *testing.T) {
	dists, err := load(t).Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(dists) == 0 {
		t.Fatal("the default set is empty")
	}
	for _, d := range dists {
		if d.Expired(time.Now()) {
			t.Errorf("%s is out of support since %s", d.Name, d.EndOfLife.Format(time.DateOnly))
		}
	}
}

func TestSelect(t *testing.T) {
	c := load(t)
	got, err := c.Select([]string{"fedora", "alpine", "fedora"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "fedora" || got[1].Name != "alpine" {
		t.Errorf("got %v", got)
	}
	if _, err := c.Select([]string{"centos"}); err == nil || !strings.Contains(err.Error(), "ubuntu-24.04") {
		t.Errorf("an unknown name should list the known ones, got %v", err)
	}
}

func TestParseRejectsUnknownKeys(t *testing.T) {
	if _, err := Parse("[[distribution]]\nname = \"x\"\nimagee = \"y\"\n"); err == nil {
		t.Error("a misspelled key was accepted")
	}
}

func TestLocalImageFollowsTheRecipe(t *testing.T) {
	d := load(t).Distributions[0]
	before := d.LocalImage("c", "arm64")
	if before == d.LocalImage("c", "amd64") || before == d.LocalImage("rust", "arm64") {
		t.Error("two different images share a name")
	}
	d.Digest = "sha256:" + strings.Repeat("0", 64)
	if d.LocalImage("c", "arm64") == before {
		t.Error("a new digest did not change the image name")
	}
}

func TestToolchains(t *testing.T) {
	dists, err := load(t).Select([]string{"gentoo", "alpine"})
	if err != nil {
		t.Fatal(err)
	}
	gentoo, alpine := dists[0], dists[1]
	if !gentoo.Provides("c") || gentoo.Provides("rust") || strings.Contains(gentoo.Containerfile("c"), "emerge") {
		t.Errorf("gentoo: got\n%s", gentoo.Containerfile("c"))
	}
	for toolchain, want := range map[string]int{NoToolchain: 0, "c": 1, "go": 2} {
		if got := strings.Count(alpine.Containerfile(toolchain), "RUN apk add"); got != want {
			t.Errorf("alpine %s: %d installations, want %d", toolchain, got, want)
		}
	}
}

func TestRollingReleasesDoNotExpire(t *testing.T) {
	if (Distribution{Rolling: true}).Expired(time.Now()) {
		t.Error("a rolling release expired")
	}
	if !(Distribution{EndOfLife: time.Now().Add(-time.Hour)}).Expired(time.Now()) {
		t.Error("an old release did not expire")
	}
}
