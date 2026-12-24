# DistroLab

Build and run a program on several Linux distributions from VS Code, and see where it fails and what differs.

![The Results view next to a C file, with an error in the Problems panel that only Alpine reports](images/screenshots/problems.png)

The extension uses the [`distrolab` command](https://github.com/mohitmishra786/distrolab#readme), which starts a new container for each distribution and removes it afterwards. Your files are mounted read-only.

## What you need

- Docker or Podman.
- The `distrolab` command. If it is not installed, the extension offers to download it from the project's GitHub releases. It compares the download with a checksum that is part of the extension.

## Commands

| Command | What it does |
|---|---|
| `DistroLab: Run File on Linux Distributions` | Compiles and runs the open C, C++, Rust or Go file |
| `DistroLab: Run File on Chosen Distributions...` | The same, on distributions you pick from a list |
| `DistroLab: Compare File across Linux Distributions` | Compares the programs that each distribution's compiler makes |
| `DistroLab: Run Project (distrolab.toml)` | Runs what the project's [`distrolab.toml`](https://github.com/mohitmishra786/distrolab#settings-for-a-project) says |
| `DistroLab: Compare Project (distrolab.toml)` | Compares what the project's `distrolab.toml` builds |
| `DistroLab: Compare Two Outputs...` | Opens what the program printed on two distributions side by side |
| `DistroLab: Check Setup` | Checks the container engine, memory, disk and emulation |
| `DistroLab: Download the distrolab Command` | Downloads the command again |

Running and comparing are also in the context menus of the editor and the Explorer.

## Results

The Results view appears after the first run. It lists the distributions with their state, and below each one the output of the build and of the program. Compiler errors are in the Problems panel at their file and line, with the names of the distributions that report them.

A comparison opens as a table of the properties that differ.

![A table that compares compiler, type, C library and other properties of the same program](images/screenshots/comparison.png)

Two outputs open in VS Code's own comparison editor.

![The output on Ubuntu and on Alpine side by side](images/screenshots/outputs.png)

Cancelling the progress notification stops the containers and removes them.

## Settings

| Setting | Meaning |
|---|---|
| `distrolab.path` | The command to use. When empty, it is looked for on the `PATH`, then among the extension's downloads. A workspace cannot change this setting. |
| `distrolab.distributions` | The distributions to use, by their name in `distrolab list`. When empty, `distrolab.toml` or the command's default set decides. |

## Limits

The extension does not start in an untrusted workspace, because it builds and runs the code in it. It starts when you use one of its commands, not when you open a file.

## Problems

Run `DistroLab: Check Setup` first. The [troubleshooting guide](https://github.com/mohitmishra786/distrolab/blob/main/docs/troubleshooting.md) covers the rest. Questions and faults go to the [issues](https://github.com/mohitmishra786/distrolab/issues).

MIT License.
