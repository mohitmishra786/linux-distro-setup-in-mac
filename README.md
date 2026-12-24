# DistroLab

DistroLab answers one question: does this program build and behave the same on every Linux distribution?

This repository holds two versions. The `distrolab` command below is new. The Docker Compose setup and the VS Code extension 1.0.7, described [further down](#linux-distro-testing-environment), are the old version.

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

Under the table is one line of explanation for each difference, and links to what the distributions say about their compilers. `--all` prints the equal properties too. Differences do not change the exit status unless you give `--fail-on-difference`.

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

# Linux Distro Testing Environment

A Docker-based setup for testing code across multiple Linux distributions from macOS. Perfect for book writing, cross-distribution testing, and ensuring code compatibility.

**Maintainer**: Mohit Mishra

> **Note**: Currently supports **C programming language only**. Support for additional languages (C++, Rust, Go, etc.) is planned for future releases.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Supported Distributions

### Debian-based
- **Ubuntu** (22.04 and latest)
- **Debian** (Bookworm)
- **Kali Linux** (Rolling)

### RPM-based
- **Fedora** (Latest)
- **CentOS** (7)
- **Rocky Linux** (Latest)
- **AlmaLinux** (Latest)
- **Oracle Linux** (9)
- **Amazon Linux** (2023)

### Other Package Managers
- **Alpine Linux** (Latest) - apk
- **Arch Linux** (Latest) - pacman
- **openSUSE Leap** (Latest) - zypper
- **openSUSE Tumbleweed** (Latest) - zypper
- **Gentoo** (Latest) - emerge

**Total: 15 Linux distributions**

## Documentation

- **[Usage Guide](USAGE_GUIDE.md)** - Comprehensive guide on integrating and using this environment in your projects
- **[VS Code Extension](vscode-extension/README.md)** - VS Code extension for easy integration

## Quick Start

### 1. Start the Environment

```bash
# Start all containers
make start

# Or start specific distro
docker-compose up -d ubuntu
```

### 2. Setup Build Tools

```bash
# Setup all distributions at once
make setup

# Or setup a specific distro
docker exec linux-book-ubuntu /scripts/setup-distro.sh ubuntu
```

### 3. Run Code

#### Option 1: Using Helper Scripts

```bash
# Compile and run a C program
./scripts/compile-and-run.sh ubuntu code/hello.c

# Run any command in a specific distro
./scripts/run-in-distro.sh ubuntu gcc --version
./scripts/run-in-distro.sh fedora readelf -h hello

# Run command in all distros
./scripts/run-all-distros.sh gcc --version
```

#### Option 2: Direct Docker Commands

```bash
# Compile a program
docker exec -w /workspace linux-book-ubuntu gcc hello.c -o hello

# Run the program
docker exec -w /workspace linux-book-ubuntu ./hello

# Check ELF header
docker exec -w /workspace linux-book-ubuntu readelf -h hello
```

#### Option 3: Interactive Shell

```bash
# Open shell in specific distro
make shell-ubuntu
# or
docker exec -it linux-book-ubuntu bash

# Then work normally inside the container
cd /workspace
gcc hello.c -o hello
./hello
```

## Directory Structure

```
.
├── docker-compose.yml      # Docker Compose configuration
├── Makefile                # Convenience commands
├── scripts/                # Helper scripts
│   ├── lib/                # Shared utilities
│   │   └── progress.sh    # Progress indicator library
│   ├── setup-distro.sh     # Install build tools
│   ├── run-in-distro.sh    # Run command in distro
│   ├── compile-and-run.sh  # Compile and run C code
│   ├── run-all-distros.sh  # Run command in all distros
│   ├── gh-labels.sh        # GitHub labels management
│   └── gh-issues.sh        # GitHub issues management
├── vscode-extension/       # VS Code extension
├── code/                   # Your C code goes here (auto-created)
├── docs/                   # Documentation
└── README.md              # This file
```

## Common Workflows

### Testing Code Across All Distributions

```bash
# 1. Create your C file in the code/ directory
cat > code/test.c << 'EOF'
#include <stdio.h>
int main() {
    printf("Hello from Linux!\n");
    return 0;
}
EOF

# 2. Compile and run in all distros
for distro in ubuntu debian fedora alpine archlinux; do
    echo "=== Testing in $distro ==="
    ./scripts/compile-and-run.sh $distro code/test.c
done
```

### Comparing ELF Output Across Distributions

```bash
# Compile in Ubuntu
./scripts/run-in-distro.sh ubuntu gcc code/hello.c -o code/hello-ubuntu

# Compile in Fedora
./scripts/run-in-distro.sh fedora gcc code/hello.c -o code/hello-fedora

# Compare ELF headers
./scripts/run-in-distro.sh ubuntu readelf -h code/hello-ubuntu
./scripts/run-in-distro.sh fedora readelf -h code/hello-fedora
```

### Testing Symbol Tables

```bash
# Compile with symbols
./scripts/run-in-distro.sh ubuntu gcc -g code/symbols.c -o code/symbols

# View symbol table
./scripts/run-in-distro.sh ubuntu nm code/symbols
./scripts/run-in-distro.sh ubuntu readelf --symbols code/symbols
```

## Available Tools

Each distribution comes with:
- `gcc` / `g++` - GNU Compiler Collection
- `make` - Build automation
- `binutils` - Binary utilities (readelf, objdump, nm, strip, etc.)
- `gdb` - GNU Debugger
- Standard C library development headers

## Examples for Your Book

### Chapter 1: Hello World Size Analysis

```bash
# Create hello.c
cat > code/hello.c << 'EOF'
#include <stdio.h>
int main() {
    printf("Hello, World!\n");
    return 0;
}
EOF

# Compile and analyze in Ubuntu
./scripts/run-in-distro.sh ubuntu gcc -o code/hello code/hello.c
./scripts/run-in-distro.sh ubuntu ls -lh code/hello
./scripts/run-in-distro.sh ubuntu readelf -h code/hello
./scripts/run-in-distro.sh ubuntu objdump -h code/hello
```

### Chapter 7: Symbol Analysis

```bash
# Create symbol showcase
cat > code/symbol_showcase.c << 'EOF'
#include <stdio.h>
int user_count = 42;
static double pi = 3.14159;
void log_message(const char *msg) {
    printf("[LOG] %s\n", msg);
}
int main(void) {
    log_message("Service starting");
    return 0;
}
EOF

# Compile and examine symbols
./scripts/run-in-distro.sh ubuntu gcc -c code/symbol_showcase.c -o code/symbol_showcase.o
./scripts/run-in-distro.sh ubuntu readelf --symbols code/symbol_showcase.o
./scripts/run-in-distro.sh ubuntu nm code/symbol_showcase.o
```

## Troubleshooting

### Container not starting
```bash
# Check if Docker is running
docker ps

# View logs
docker-compose logs ubuntu
```

### Build tools not found
```bash
# Re-run setup for specific distro
docker exec linux-book-ubuntu /scripts/setup-distro.sh ubuntu
```

### Permission issues
```bash
# Make scripts executable
chmod +x scripts/*.sh
```

## Cleanup

```bash
# Stop all containers
make stop

# Remove all containers
make clean

# Remove volumes (if needed)
docker-compose down -v
```

## Progress Indicators

All scripts now include progress indicators showing:
- Step-by-step progress (e.g., [1/4] Checking container status...)
- Status messages ([OK], [FAIL], [INFO], [WARN])
- Summary statistics with success rates and timing

The VS Code extension also displays progress notifications:
- Setup progress for each distribution
- Compilation progress for each step
- Test progress across all distributions

## Tips

1. **Code Persistence**: All code in the `code/` directory is shared across all containers, so you can compile in one distro and examine in another.

2. **Quick Testing**: Use `./scripts/compile-and-run.sh` for quick compile-and-test cycles with progress tracking.

3. **Batch Operations**: Use `./scripts/run-all-distros.sh` to verify behavior across all distributions with detailed progress.

4. **Interactive Development**: Use `make shell-<distro>` for interactive debugging and exploration.

5. **Version Differences**: Different distros may have different versions of GCC and binutils. Use `gcc --version` to check.

6. **VS Code Extension**: Install the extension from `vscode-extension/` for integrated progress tracking and easy access to all features.

## Next Steps

1. Create your C code examples in the `code/` directory
2. Use the helper scripts to test across distributions
3. Compare outputs to ensure consistency
4. Document any distro-specific differences in your book

Happy coding!

