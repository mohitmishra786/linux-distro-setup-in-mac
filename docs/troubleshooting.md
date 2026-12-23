# Troubleshooting

Start with `distrolab doctor`. It checks the engine, the memory, the disk, the mounts and the emulation, and prints a fix under each problem. The cases below are the ones it cannot see.

**The program passes on my machine and fails here for lack of a file.** Only the project is copied. The project is the nearest directory with a `distrolab.toml` or a Git repository. Name a larger one with `--project`.

**The build needs to download something.** Containers have no network during a run. Add `--network`, or fetch the dependencies first, for example with `go mod vendor` or `cargo vendor`.

**The build needs a library or tool that is not there.** The images hold a compiler, `make` and the C library's headers. Other packages cannot be added yet. Vendor the library, or open an issue that names the package.

**"requires go >= ..." or an old `rustc`.** Each distribution's own compiler is used on purpose. The result means that the project does not build with it.

**The result is "timeout".** The build and the run have 2 minutes each. Raise the limit with `--timeout 10m`.

**"used more than the memory limit".** Raise the limit with `--memory 4096`. Fewer distributions then run at once.

**A test needs root or a special device.** Programs run as an unprivileged user without extra rights, and this cannot be changed.

**The first run is slow.** It downloads each distribution and installs a compiler. Later runs reuse the images. `distrolab list` shows which ones exist.

**The disk fills up.** `distrolab clean` removes DistroLab's images. The engine's build cache is shared with other projects, so `docker builder prune` is left to you.
