# DistroLab

DistroLab answers one question: does this program build and behave the same on every Linux distribution?

It compiles and runs a program on up to 15 distributions, each in its own container and with its own compiler, and shows where the program fails and what differs. There is a command, and a [VS Code extension](#vs-code) that uses it.

## The distrolab command

It needs Docker or Podman. Install it in one of these ways:

```bash
brew install mohitmishra786/tap/distrolab                            # macOS and Linux
go install github.com/mohitmishra786/distrolab/cmd/distrolab@latest  # Go 1.26 or newer
```

```powershell
scoop bucket add mohitmishra786 https://github.com/mohitmishra786/scoop-bucket
scoop install mohitmishra786/distrolab
```

The [releases](https://github.com/mohitmishra786/distrolab/releases) have archives for Linux, macOS and Windows, with checksums.

```text
$ distrolab run testdata/libc/libc.c
DISTRIBUTION   ARCH   RESULT  TIME   COMPILER
ubuntu-24.04   arm64  pass    2.19s  gcc (Ubuntu 13.3.0-6ubuntu2~24.04.2) 13.3.0
debian-stable  arm64  pass    1.96s  gcc (Debian 14.2.0-19) 14.2.0
fedora         arm64  pass    2.05s  gcc (GCC) 16.2.1 20261029 (Red Hat 16.2.1-3)
alpine         arm64  pass    1.42s  gcc (Alpine 15.2.0) 15.2.0

Output on ubuntu-24.04, debian-stable, fedora:
    glibc

Output on alpine:
    not glibc
```

| Command | What it does |
|---|---|
| `distrolab run hello.c` | Compiles and runs a C, C++, Rust or Go program on each distribution |
| `distrolab run main.c util.c --compiler-arg=-lm -- input.txt` | Passes arguments to the compiler and to the program |
| `distrolab run -- make test` | Runs a command in a copy of the project |
| `distrolab diff hello.c` | Builds everywhere and shows what differs |
| `distrolab diff --binary build/app -- make` | Compares a program that a command builds |
| `distrolab check ./mybinary` | Shows where an existing Linux program starts, and what is missing elsewhere |
| `distrolab list` | Shows the distributions, their architectures and which images are built |
| `distrolab doctor` | Checks the container engine, memory, disk and emulation |
| `distrolab clean` | Removes DistroLab's images and containers |

`distrolab run --help` lists the options. `--on` chooses distributions and `--arch` the architecture. `--format` writes `text`, `json`, `markdown` or `junit`.

The first run on a distribution builds an image with the compiler and needs the network. Later runs reuse it.

### Distributions

A run uses these unless `--on` or `distrolab.toml` says otherwise: `ubuntu-24.04`, `ubuntu-26.04`, `debian-stable`, `fedora`, `opensuse-leap`, `rocky`, `arch` and `alpine`.

Available with `--on`: `ubuntu-22.04`, `opensuse-tumbleweed`, `almalinux`, `oraclelinux`, `amazonlinux`, `kali` and `gentoo`.

All have C, C++, Rust and Go from the distribution's own packages, except Gentoo, which has only C and C++. All exist for x86-64 and Arm64, except Arch Linux, which publishes only an x86-64 image. CI tests each one on both architectures. The base images are pinned by digest in [distributions.toml](internal/catalog/distributions.toml).

### What differs

`distrolab diff` compares the programs that each distribution's own compiler makes, and what they do. This is part of its output for a small C program on four Arm64 images:

```text
PROPERTY           VALUE                       DISTRIBUTIONS
compiler           gcc 13.3.0                  ubuntu-24.04
                   gcc 14.2.0                  debian-stable
                   gcc 16.2.1                  fedora
                   gcc 15.2.0                  alpine
type               PIE                         ubuntu-24.04, debian-stable, alpine
                   not PIE                     fedora
c library          glibc                       ubuntu-24.04, debian-stable, fedora
                   musl                        alpine
binding            immediate                   ubuntu-24.04, alpine
                   lazy                        debian-stable, fedora
```

Under the table is one line of explanation for each difference, and links to the distributions' own pages about compiler options. `--all` prints the equal properties too. Differences do not change the exit status unless you give `--fail-on-difference`.

### Where a program starts

`distrolab check` takes a program that is already built. It compares the libraries and symbol versions the program needs with those in each distribution's plain image, then starts it there. A program built on Fedora that calls `pthread_gettid_np` gives this:

```text
$ distrolab check ./gettid
gettid: arm64 not PIE glibc 2.42 or newer, libraries: libc.so.6

DISTRIBUTION   ARCH   RESULT  DETAIL
ubuntu-24.04   arm64  fail    will not start: libc.so.6 has no version GLIBC_2.42, the newest is GLIBC_2.39. It is needed for pthread_gettid_np
debian-stable  arm64  fail    will not start: libc.so.6 has no version GLIBC_2.42, the newest is GLIBC_2.41. It is needed for pthread_gettid_np
fedora         arm64  pass    started
alpine         arm64  fail    will not start: the dynamic loader /lib/ld-linux-aarch64.so.1 does not exist
```

Without arguments the program is started with `--version`, and any exit status counts as started. Put arguments of your own after `--`, and then the program has to exit with status 0. A library that a package would add counts as missing.

### Settings for a project

A `distrolab.toml` at the top of a project says what `distrolab run` and `distrolab diff` do without arguments. Options on the command line win over it.

```toml
command = ["make", "test"]          # or files = ["main.c", "util.c"]
binary = "build/app"                # what diff compares after a command
on = ["ubuntu-24.04", "alpine"]
timeout = "5m"
expected_differences = ["compiler", "c library"]
```

The other settings are `compiler_args`, `program_args`, `lang`, `project`, `arch`, `jobs`, `memory`, `pids`, `network` and `strict`. They mean the same as the options.

### In GitHub Actions

The action installs the release that belongs to it, compares its checksum, runs the command and writes the result to the job's summary.

```yaml
runs-on: ubuntu-24.04    # or ubuntu-24.04-arm
steps:
  - uses: actions/checkout@v7
  - uses: mohitmishra786/distrolab@action-v1
    with:
      command: diff      # run, diff or check
      args: --on ubuntu-24.04,alpine hello.c
```

Without `args` it does what `distrolab.toml` says. An empty `command` only installs `distrolab` for later steps. The step fails when the command does.

### When something does not work

Run `distrolab doctor` first. It tries what every run needs and says how to fix what fails. [Troubleshooting](docs/troubleshooting.md) covers the rest.

### Limits and exit status

**What a program can reach.** Each run gets a new container, which is removed afterwards, also after Ctrl-C. The project is mounted read-only and copied, so your files do not change. The program runs as an unprivileged user, without network access, within 2 GiB of memory, 512 processes and 2 minutes. Options change the limits and allow the network.

**What counts as the project.** The nearest directory around the file that has a `distrolab.toml` or is a Git repository, or else the file's own directory. All of it is copied into each container. `--project` names another directory.

**Exit status.** 0 when every tested distribution passes, 1 when one fails or none could be tested, 2 for a mistake in the command line, 3 when Docker or Podman is missing or does not respond, 130 after Ctrl-C. A distribution that lacks the compiler, or has no image for the architecture, is shown as "not available" and does not fail the run. `--strict` makes it fail.

**For programs that call DistroLab.** `--format json` prints one object, and `schema` in it goes up when a field changes its meaning. With `DISTROLAB_STOP_WITH_STDIN=1` in the environment, closing the standard input works like Ctrl-C, also on Windows.

## VS Code

Install [DistroLab](https://marketplace.visualstudio.com/items?itemName=mohitmishra.distrolab) from the Marketplace, or with `code --install-extension mohitmishra.distrolab`. The [extension](vscode-extension/README.md) runs and compares the open file or the project. It shows the results in a view, compiler errors in the Problems panel, and two outputs side by side.

## Development

The command is written in Go and calls Docker or Podman through their command lines.

```bash
go test ./...                                                  # no container engine needed
DISTROLAB_TEST_ON=alpine go test -tags integration ./integration  # needs Docker or Podman
```

CI runs the integration tests for every distribution in the list on x86-64 and Arm64, with Docker. Alpine and Fedora are tested with Podman too. On macOS they run for Alpine with Docker in Colima, on an Intel runner. On Windows only the tests with a stand-in for the engine run.

`docs/v1-faults.md` lists the faults of version 1.0.7, which was a set of shell scripts, and the test that covers each of them now. `code/` holds sample programs from that time.

## License

[MIT](LICENSE)
