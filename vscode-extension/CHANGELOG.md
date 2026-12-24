# Changelog

## Unreleased

- The extension downloads `distrolab` 1.1.1.

## 2.0.0

The extension is new. It uses the `distrolab` command instead of its own shell scripts and Docker Compose file.

- Results view, compiler errors in the Problems panel, a table of differences, and two outputs side by side.
- Each run gets new containers, which are removed afterwards. The old containers named `linux-book-*` are not used any more. `docker ps --all --filter name=linux-book-` lists them, and you can remove them.
- C++, Rust and Go files are compiled with their own compilers. Before, all of them went to `gcc`.
- The whole project is available to the build, not only the open file.
- The extension starts when one of its commands is used, and does not run in an untrusted workspace.

Commands and settings have changed:

| 1.0.7 | 2.0.0 |
|---|---|
| `distrolab.compileRun`, `distrolab.testAll` | `distrolab.run` |
| `distrolab.compileRunDistro`, `distrolab.selectDistro` | `distrolab.runOn`, and the setting `distrolab.distributions` |
| `distrolab.setup`, `distrolab.startContainers`, `distrolab.stopContainers`, setting `distrolab.autoSetup` | Not needed any more |
| Setting `distrolab.defaultDistro` | Setting `distrolab.distributions` |

## 1.0.7 and before

See the [releases](https://github.com/mohitmishra786/distrolab/releases) of that time.
