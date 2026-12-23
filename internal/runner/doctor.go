package runner

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mohitmishra786/distrolab/internal/catalog"
	"github.com/mohitmishra786/distrolab/internal/engine"
)

// Outcomes of a check.
const (
	CheckOK      = "ok"
	CheckWarning = "warning" // DistroLab works, with a limit
	CheckFailed  = "failed"
)

// Finding is what doctor says about one part of the setup.
type Finding struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

const (
	gib = 1 << 30
	// An image with one toolchain takes up to about 1 GiB, and the default set
	// has several.
	enoughDisk = 10 * gib
)

// Doctor tries what every run needs: downloading an image, starting a container
// that sees dir, and enforcing limits. It uses the plain image of dist, which
// should be a small one.
func Doctor(ctx context.Context, e *engine.Engine, dist catalog.Distribution, dir string, o Options) []Finding {
	findings := []Finding{
		{Name: "engine", Status: CheckOK, Detail: fmt.Sprintf("%s %s, %s, %d CPUs", e.Name, e.Version, e.Arch, e.CPUs)},
		memoryFinding(e.Memory, o.Memory, Jobs(e.CPUs, e.Memory, o.Memory)),
	}
	o.Arch = e.Arch
	findings = append(findings, (&job{Options: o, engine: e, dist: dist, runID: "doctor"}).examine(ctx, dir)...)

	other := map[string]string{"amd64": "arm64", "arm64": "amd64"}[e.Arch]
	if other == "" {
		return findings
	}
	o.Arch = other
	j := &job{Options: o, engine: e, dist: dist, runID: "doctor"}
	// Building the image runs a command in it, which needs the emulation.
	if err := j.ensureImage(ctx, dist.LocalImage(catalog.NoToolchain, other), catalog.NoToolchain); err != nil {
		return append(findings, Finding{
			Name: "emulation", Status: CheckWarning, Detail: fmt.Sprintf("%s images do not run here", other),
			Fix: fmt.Sprintf("Only needed for --arch %s. See https://docs.docker.com/build/building/multi-platform/", other),
		})
	}
	return append(findings, Finding{Name: "emulation", Status: CheckOK, Detail: other + " images run, emulated"})
}

func memoryFinding(total, limit int64, jobs int) Finding {
	f := Finding{Name: "memory", Status: CheckOK,
		Detail: fmt.Sprintf("%.1f GiB, enough for %d distributions at once", float64(total)/gib, jobs)}
	if total < limit {
		f.Status = CheckWarning
		f.Detail = fmt.Sprintf("%.1f GiB, less than the limit of %.1f GiB for one container", float64(total)/gib, float64(limit)/gib)
		f.Fix = "Give the engine's virtual machine more memory, or use a lower --memory."
	}
	return f
}

// examine starts a container and looks around in it.
func (j *job) examine(ctx context.Context, dir string) []Finding {
	image := j.dist.LocalImage(catalog.NoToolchain, j.Arch)
	if err := j.ensureImage(ctx, image, catalog.NoToolchain); err != nil {
		return []Finding{{
			Name: "images", Status: CheckFailed, Detail: fmt.Sprintf("could not build an image from %s: %v", j.dist.Reference(), err),
			Fix: "Check that the engine can reach the registry, including through a proxy.",
		}}
	}
	findings := []Finding{{Name: "images", Status: CheckOK, Detail: "an image was downloaded and built"}}

	stop, err := j.startNamed(ctx, fmt.Sprintf("distrolab-doctor-%d", time.Now().UnixNano()), image, dir, "/src")
	defer stop()
	if err != nil {
		return append(findings, Finding{
			Name: "container", Status: CheckFailed, Detail: err.Error(),
			Fix: fmt.Sprintf("If this is about the path, share %s with the engine's virtual machine.", dir),
		})
	}
	findings = append(findings, Finding{Name: "container", Status: CheckOK, Detail: "a container starts and can mount " + dir})

	limit, err := j.stepAs(ctx, "root", "/", setupTime, []string{"cat", "/sys/fs/cgroup/memory.max"})
	if err != nil || strings.TrimSpace(limit.Stdout) != strconv.FormatInt(j.Memory, 10) {
		findings = append(findings, Finding{
			Name: "limits", Status: CheckWarning, Detail: "could not confirm that the memory limit is enforced",
			Fix: "Limits need control groups version 2. Rootless engines also need them delegated to the user.",
		})
	} else {
		findings = append(findings, Finding{Name: "limits", Status: CheckOK, Detail: "the memory limit is enforced"})
	}

	df, err := j.stepAs(ctx, "root", "/", setupTime, []string{"df", "-Pk", "/"})
	free, ok := int64(0), false
	if err == nil {
		free, ok = freeSpace(df.Stdout)
	}
	disk := Finding{Name: "disk", Status: CheckOK, Detail: fmt.Sprintf("%.1f GiB free for images", float64(free)/gib)}
	switch {
	case !ok:
		disk.Status, disk.Detail = CheckWarning, "could not read the free space"
	case free < enoughDisk:
		disk.Status = CheckWarning
		disk.Fix = "The images of the default set may not fit. Free some space, or choose fewer distributions with --on. distrolab clean removes DistroLab's images."
	}
	return append(findings, disk)
}

// freeSpace reads the available bytes from the output of df -Pk.
func freeSpace(df string) (int64, bool) {
	lines := strings.Split(strings.TrimSpace(df), "\n")
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 6 {
		return 0, false
	}
	kib, err := strconv.ParseInt(fields[3], 10, 64)
	return kib * 1024, err == nil
}
