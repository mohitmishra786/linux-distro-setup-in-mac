// Package engine drives Docker or Podman through its command line. Every call
// passes an argument array, so no file name is ever read by a host shell.
package engine

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Engine is a working Docker or Podman.
type Engine struct {
	path    string
	Name    string // docker or podman
	Version string
	Arch    string // what the engine runs natively, as amd64 or arm64
	CPUs    int
	Memory  int64 // bytes
}

// UnavailableError means that no engine can be used.
type UnavailableError struct{ Reason string }

func (e *UnavailableError) Error() string { return e.Reason }

// Detect finds a working engine. A non-empty name restricts the search to that
// program. Otherwise Docker is tried first, then Podman.
func Detect(ctx context.Context, name string) (*Engine, error) {
	names := []string{"docker", "podman"}
	if name != "" {
		names = []string{name}
	}
	var reasons []string
	for _, n := range names {
		path, err := exec.LookPath(n)
		if err != nil {
			reasons = append(reasons, n+" is not installed")
			continue
		}
		e, err := probe(ctx, path)
		if err == nil {
			return e, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reasons = append(reasons, fmt.Sprintf("%s does not respond: %v", n, err))
	}
	return nil, &UnavailableError{Reason: "no working container engine: " + strings.Join(reasons, "; ")}
}

// info holds the fields used from "docker info" and "podman info". The two
// programs print different JSON, and a docker command may really be Podman.
type info struct {
	ServerVersion string
	Architecture  string
	NCPU          int
	MemTotal      int64
	ServerErrors  []string
	Host          *struct {
		Arch     string `json:"arch"`
		CPUs     int    `json:"cpus"`
		MemTotal int64  `json:"memTotal"`
	} `json:"host"`
	Version struct {
		Version string
	} `json:"version"`
}

func probe(ctx context.Context, path string) (*Engine, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	e := &Engine{path: path}
	var stdout, stderr bytes.Buffer
	status, err := e.command(ctx, &stdout, &stderr, "info", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	var i info
	if jsonErr := json.Unmarshal(stdout.Bytes(), &i); jsonErr != nil || status != 0 {
		if len(i.ServerErrors) > 0 {
			return nil, errors.New(i.ServerErrors[0])
		}
		return nil, errors.New(lastLine(stderr.String(), fmt.Sprintf("exit status %d", status)))
	}
	switch {
	case i.Host != nil:
		e.Name, e.Version = "podman", i.Version.Version
		e.Arch, e.CPUs, e.Memory = i.Host.Arch, i.Host.CPUs, i.Host.MemTotal
	case i.ServerVersion != "":
		e.Name, e.Version = "docker", i.ServerVersion
		e.Arch, e.CPUs, e.Memory = i.Architecture, i.NCPU, i.MemTotal
	case len(i.ServerErrors) > 0:
		return nil, errors.New(i.ServerErrors[0])
	default:
		return nil, errors.New("it reported no server version")
	}
	switch e.Arch {
	case "x86_64":
		e.Arch = "amd64"
	case "aarch64":
		e.Arch = "arm64"
	}
	return e, nil
}

// Ping checks that the engine still answers.
func (e *Engine) Ping(ctx context.Context) error {
	_, err := probe(ctx, e.path)
	return err
}

// command runs the engine and returns its exit status. The error is set only
// when the process could not run to its end.
func (e *Engine) command(ctx context.Context, stdout, stderr io.Writer, args ...string) (int, error) {
	cmd := exec.CommandContext(ctx, e.path, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 2 * time.Second
	detach(cmd)
	err := cmd.Run()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// output runs a command that is expected to succeed.
func (e *Engine) output(ctx context.Context, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	status, err := e.command(ctx, &stdout, &stderr, args...)
	if err != nil {
		return "", err
	}
	if status != 0 {
		return "", fmt.Errorf("%s %s: %s", e.Name, args[0], lastLine(stderr.String(), fmt.Sprintf("exit status %d", status)))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// HasImage reports whether a local image exists.
func (e *Engine) HasImage(ctx context.Context, image string) (bool, error) {
	status, err := e.command(ctx, io.Discard, io.Discard, "image", "inspect", image)
	return status == 0, err
}

// BuildError carries the engine's build log.
type BuildError struct{ Log string }

func (e *BuildError) Error() string { return lastLine(e.Log, "image build failed") }

// Build creates an image from a recipe that needs no other files.
func (e *Engine) Build(ctx context.Context, image, arch, containerfile string) error {
	dir, err := os.MkdirTemp("", "distrolab-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "Containerfile")
	if err := os.WriteFile(file, []byte(containerfile), 0o600); err != nil {
		return err
	}
	var log bytes.Buffer
	status, err := e.command(ctx, &log, &log, "build", "--platform", "linux/"+arch, "--tag", image, "--file", file, dir)
	if err != nil {
		return err
	}
	if status != 0 {
		return &BuildError{Log: log.String()}
	}
	return nil
}

// ContainerOptions describes the container for one distribution in one run.
type ContainerOptions struct {
	Name     string
	RunID    string
	Image    string
	Arch     string
	Source   string // host file or directory, mounted read-only
	Target   string // where it is mounted
	Memory   string
	PIDs     int
	Network  bool
	Lifetime time.Duration // the container stops by itself after this
}

// Start creates a container that waits for Exec calls.
//
// The main process is a sleep with an end, and the container removes itself when
// it stops. So a container goes away even when DistroLab is killed and cannot
// clean up.
func (e *Engine) Start(ctx context.Context, o ContainerOptions) error {
	mount, err := bindMount(o.Source, o.Target)
	if err != nil {
		return err
	}
	network := "none"
	if o.Network {
		network = "bridge"
	}
	_, err = e.output(ctx, "run", "--detach", "--rm", "--init", "--pull", "never",
		"--name", o.Name,
		"--label", "distrolab=container", "--label", "distrolab.run="+o.RunID,
		"--platform", "linux/"+o.Arch,
		"--network", network,
		"--memory", o.Memory, "--memory-swap", o.Memory,
		"--pids-limit", fmt.Sprint(o.PIDs),
		// Root is used only to copy the project in. These three let it read
		// and hand over files that belong to another user.
		"--cap-drop", "ALL", "--cap-add", "CHOWN", "--cap-add", "DAC_OVERRIDE", "--cap-add", "FOWNER",
		"--security-opt", "no-new-privileges",
		// Without this, SELinux hosts deny access to the mount. The
		// alternative relabels the user's own files.
		"--security-opt", "label=disable",
		"--mount", mount,
		"--entrypoint", "sleep",
		o.Image, fmt.Sprint(int(o.Lifetime.Seconds())))
	return err
}

// bindMount writes a --mount value. The engines read it as one CSV record, so a
// path with a comma or a quote needs CSV quoting.
func bindMount(source, target string) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write([]string{"type=bind", "source=" + source, "target=" + target, "readonly"}); err != nil {
		return "", err
	}
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n"), w.Error()
}

// Exec runs a command in a container and returns its exit status.
func (e *Engine) Exec(ctx context.Context, container, user, dir string, stdout, stderr io.Writer, command ...string) (int, error) {
	args := append([]string{"exec", "--user", user, "--workdir", dir, container}, command...)
	return e.command(ctx, stdout, stderr, args...)
}

// Running reports whether the container is still up. A container that does not
// exist is not running. The error means that the engine gave no answer.
func (e *Engine) Running(ctx context.Context, container string) (bool, error) {
	state, err := e.output(ctx, "inspect", "--type", "container", "--format", "{{.State.Running}}", container)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such") {
		return false, nil
	}
	return state == "true", err
}

// CopyOut copies the contents of a container directory into a host directory.
func (e *Engine) CopyOut(ctx context.Context, container, from, to string) error {
	// The engine reads a relative path with a colon as container:path.
	to, err := filepath.Abs(to)
	if err != nil {
		return err
	}
	_, err = e.output(ctx, "cp", container+":"+from+"/.", to)
	return err
}

// Remove force-removes containers.
func (e *Engine) Remove(ctx context.Context, containers ...string) error {
	_, err := e.output(ctx, append([]string{"rm", "--force"}, containers...)...)
	return err
}

// Containers lists the IDs of all DistroLab containers.
func (e *Engine) Containers(ctx context.Context) ([]string, error) {
	out, err := e.output(ctx, "ps", "--all", "--quiet", "--filter", "label=distrolab=container")
	return strings.Fields(out), err
}

// Images lists all DistroLab images by name. An image without a name is listed by
// its ID. Two runs that build the same image at the same time leave one behind.
func (e *Engine) Images(ctx context.Context) ([]string, error) {
	out, err := e.output(ctx, "images", "--filter", "label=distrolab=image", "--format", "{{.ID}} {{.Repository}}:{{.Tag}}")
	if err != nil {
		return nil, err
	}
	var images []string
	for line := range strings.Lines(out) {
		id, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		if strings.Contains(name, "<none>") {
			name = id
		}
		if !slices.Contains(images, name) {
			images = append(images, name)
		}
	}
	return images, nil
}

// RemoveImages removes images by name or ID.
func (e *Engine) RemoveImages(ctx context.Context, images ...string) error {
	_, err := e.output(ctx, append([]string{"rmi"}, images...)...)
	return err
}

func lastLine(text, fallback string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return fallback
}
