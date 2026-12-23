// Package catalog holds the list of distributions and turns an entry into the
// recipe for its local image.
package catalog

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed distributions.toml
var data string

// Label marks every image and container that DistroLab creates.
const Label = "distrolab"

// NoToolchain asks for the plain image, as it is without a compiler.
const NoToolchain = "base"

// User is the unprivileged account that builds and runs programs.
const User = "distrolab"

// Distribution is one entry of distributions.toml.
type Distribution struct {
	Name           string              `toml:"name"`
	Title          string              `toml:"title"`
	Image          string              `toml:"image"`
	Tag            string              `toml:"tag"`
	Digest         string              `toml:"digest"`
	Architectures  []string            `toml:"architectures"`
	PackageManager string              `toml:"package_manager"`
	Install        string              `toml:"install"`
	EndOfLife      time.Time           `toml:"end_of_life"`
	Rolling        bool                `toml:"rolling"` // without an end of life
	Default        bool                `toml:"default"`
	Toolchains     map[string][]string `toml:"toolchains"`
	Included       []string            `toml:"included"` // toolchains already in the image

	// CompilerDefaults is a page about the options this distribution's
	// compiler uses by default. It is empty when none was found.
	CompilerDefaults string `toml:"compiler_defaults"`
}

// Catalog is the whole data file.
type Catalog struct {
	Checked       time.Time      `toml:"checked"`
	Distributions []Distribution `toml:"distribution"`
}

// Load reads the built-in list.
func Load() (*Catalog, error) { return Parse(data) }

// Parse reads a list and rejects keys it does not know.
func Parse(text string) (*Catalog, error) {
	var c Catalog
	meta, err := toml.Decode(text, &c)
	if err != nil {
		return nil, fmt.Errorf("distribution list: %w", err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return nil, fmt.Errorf("distribution list: unknown key %s", unknown[0])
	}
	return &c, nil
}

// Select returns the named distributions in the order given, or the default set
// when names is empty.
func (c *Catalog) Select(names []string) ([]Distribution, error) {
	var out []Distribution
	if len(names) == 0 {
		for _, d := range c.Distributions {
			if d.Default {
				out = append(out, d)
			}
		}
		return out, nil
	}
	for _, name := range names {
		i := slices.IndexFunc(c.Distributions, func(d Distribution) bool { return d.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("unknown distribution %q (known: %s)", name, strings.Join(c.Names(), ", "))
		}
		if !slices.ContainsFunc(out, func(d Distribution) bool { return d.Name == name }) {
			out = append(out, c.Distributions[i])
		}
	}
	return out, nil
}

// Names lists every distribution in file order.
func (c *Catalog) Names() []string {
	var names []string
	for _, d := range c.Distributions {
		names = append(names, d.Name)
	}
	return names
}

// Reference is the image pinned by digest.
func (d Distribution) Reference() string { return d.Image + "@" + d.Digest }

// Supports reports whether the distribution's image exists for arch.
func (d Distribution) Supports(arch string) bool { return slices.Contains(d.Architectures, arch) }

// Expired reports whether regular support ended before now.
func (d Distribution) Expired(now time.Time) bool { return !d.Rolling && now.After(d.EndOfLife) }

// Provides reports whether a toolchain is in the image or can be installed.
func (d Distribution) Provides(toolchain string) bool {
	return toolchain == NoToolchain || len(d.Toolchains[toolchain]) > 0 || slices.Contains(d.Included, toolchain)
}

// Containerfile is the recipe for the local image with a toolchain installed.
// The C toolchain comes with every other one because Rust and cgo link with it.
func (d Distribution) Containerfile(toolchain string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FROM %s\n", d.Reference())
	needed := []string{"c", toolchain}
	if toolchain == NoToolchain {
		needed = nil
	}
	for _, t := range slices.Compact(needed) {
		if !slices.Contains(d.Included, t) {
			fmt.Fprintf(&b, "RUN %s\n", d.installCommand(t))
		}
	}
	// The account is written directly because useradd and adduser differ
	// between distributions, and some images already use uid 1000.
	fmt.Fprintf(&b, "RUN echo '%[1]s:x:10001:10001::/home/%[1]s:/bin/sh' >>/etc/passwd"+
		" && echo '%[1]s:x:10001:' >>/etc/group"+
		" && mkdir -p /home/%[1]s /work /out"+
		" && chown 10001:10001 /home/%[1]s /work /out\n", User)
	// Go would otherwise download another version when go.mod asks for one, and
	// the test would no longer use the distribution's own compiler.
	b.WriteString("ENV GOTOOLCHAIN=local\n")
	fmt.Fprintf(&b, "LABEL %s=image %s.distribution=%s\n", Label, Label, d.Name)
	b.WriteString("WORKDIR /work\n")
	return b.String()
}

func (d Distribution) installCommand(toolchain string) string {
	return strings.ReplaceAll(d.Install, "{packages}", strings.Join(d.Toolchains[toolchain], " "))
}

// LocalImage names the local image. The name changes when the recipe does, so an
// old image is never reused by mistake. The localhost prefix keeps the engine
// from looking for it on a public registry.
func (d Distribution) LocalImage(toolchain, arch string) string {
	sum := sha256.Sum256([]byte(d.Containerfile(toolchain)))
	return fmt.Sprintf("localhost/distrolab/%s:%s-%s-%s", d.Name, toolchain, arch, hex.EncodeToString(sum[:6]))
}
