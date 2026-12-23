# Faults in version 1.0.7

These faults were found by reading the source of version 1.0.7 on 2026-12-24. The script `tests/v1-faults/reproduce.sh` then showed each one by running that source, on `ubuntu-24.04` and `ubuntu-24.04-arm` ([workflow run](https://github.com/mohitmishra786/distrolab/actions/runs/51433954158)). The extension faults run the extension's own compiled code against a small stand-in for the `vscode` module.

| # | Fault | What the script saw |
|---|---|---|
| 1 | `run-all-distros.sh --compile` always ends with `exit 0` | All 15 distributions failed, exit status 0 |
| 2 | `compile-and-run.sh` ignores the exit status of the program | The program called `abort()`, exit status 0, last line `[OK] Execution complete` |
| 3 | The extension offers C++, Rust and Go files, the script always runs `gcc` | Valid `.cpp`, `.rs` and `.go` programs all fail to compile |
| 4 | Only the open file is copied into the container | `greet.c:2:10: fatal error: greet.h: No such file or directory` |
| 5 | `run-in-distro.sh` calls `bash`, which Alpine does not have | Exit status 127, `exec: "bash": executable file not found in $PATH` |
| 6 | Images are fixed to `linux/amd64` | 14 of the 15 images. Alpine is the exception. On an Apple Silicon Mac `uname -m` prints `x86_64`. On Arm Linux without emulation the image does not start: `exec format error` |
| 7 | The extension writes into its own installation directory, and equal names overwrite each other | Two files named `main.c` from different projects both went to `<extension>/bundled/code/main.c`, and only the second was left |
| 8 | File names pass through a shell unquoted | Opening a file named `a;touch injected;.c` ran `touch injected` |
| 9 | One running container counts as all running | With only `linux-book-alpine` up, `checkContainersRunning()` returns true |
| 10 | Containers stay up after use | Containers were still up after the run ended, and all 15 services run `tail -f /dev/null` |
| 11 | The Gentoo setup hides its errors with `\|\| true` | Both `emerge` commands failed, exit status 0, `Setup complete for gentoo!` |
| 12 | CentOS 7 no longer receives updates | Support ended on 2024-06-30. `yum makecache` fails: `Could not retrieve mirrorlist` |
| 13 | The extension's README describes things that do not exist | The settings `dockerComposePath` and `scriptsPath` and the Problems panel entries are not in the code. The README says 16 distributions, the code has 15 |

Faults 2, 3, 10 and 12 need a machine that can run amd64 images, so the Arm job skips them. The x86-64 job skips fault 6.

## Tests for the new version

| # | Test that fails if the fault comes back |
|---|---|
| 1 | `TestExitStatus`, `TestCompileError` |
| 2 | `TestCrash` |
| 3 | `TestLanguages` |
| 4 | `TestHeaderInAnotherDirectoryAndSecondFile` |
| 5 | Every integration test runs on Alpine without `bash` |
| 6 | `TestNativeArchitecture`, `TestOtherArchitectureIsMarked` |
| 7 | `TestCommandInACopyOfTheProject`, `TestOutputDirectoryIsNotOverwritten`. The extension writes no files into its own directory |
| 8 | `TestOddNames`, `TestNamesReachTheEngineUnchanged` |
| 9 | `TestEveryRunStartsItsOwnContainers` |
| 10 | `TestContainersAreIsolatedAndRemoved`, `TestInterruptLeavesNoContainers` |
| 11 | `TestFailedImageBuildIsReported`, `TestEntriesAreComplete` |
| 12 | `TestDefaultsAreSupported` |
| 13 | The tests under "README" and "puts a compiler error in the Problems panel" in the extension |

Faults 7, 8, 9 and 13 were also in the extension. Version 2.0.0 has no code for containers, passes file names as arguments without a shell, and keeps its download in the storage directory that VS Code gives it.
