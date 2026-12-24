# Issue triage, 2026-12-24

The maintainer agreed to this proposal for the 16 issues that were open. Those marked "fixed" or "close" were closed after #22. #9 was closed after #26, which added `distrolab doctor`. #3 and #11 were closed when the old scripts were removed.

| Issue | Proposal | Reason |
|---|---|---|
| #3 Progress indicators | Close when the old scripts are removed | The command prints plain lines and no escape sequences |
| #4 Alpine shell differences | Fixed by `distrolab run` | Nothing in the container needs `bash` |
| #5 Error handling | Fixed by `distrolab run` | Exit statuses 0, 1, 2 and 3 are tested, and output and errors are separate in the JSON |
| #6 Parallel compilation | Fixed by `distrolab run` | Distributions run side by side, `--jobs` sets the number |
| #7 Cache for build artifacts | Close | The images with the compilers are reused. Reusing an old program would hide a change in a distribution, which is what the tool looks for |
| #8 Logging with timestamps | Close | `--format json` records the build and the run with their output and duration. It has no timestamps and leaves out internal steps such as copying the project. Nobody has asked for log files |
| #9 Troubleshooting guide | Still wanted | `distrolab doctor` should find most of these problems. The guide can then be short |
| #10 Performance tuning guide | Close | It describes settings of the old containers. The number of parallel jobs now follows from the engine's CPUs and memory |
| #11 Shared script library | Close when the old scripts are removed | The command has no scripts to share code between |
| #12 C++ support | Fixed by `distrolab run` | Tested on four distributions |
| #13 Rust support | Fixed by `distrolab run` | Tested on four distributions with each distribution's own `rustc` |
| #14 Go support | Fixed by `distrolab run` | Tested on four distributions with each distribution's own `go` |
| #15 Kubernetes | Close | It does not help to answer whether a program behaves the same on every distribution |
| #16 Web dashboard | Close | Same reason. The JSON output lets others build one |
| #17 Multi-stage images | Close | Images are built once per toolchain and reused. Publishing ready-made images is a separate question, worth asking if people complain about the first run |
| #18 Parallel job framework | Close as a duplicate of #6 | The retry logic is not planned, because a retry hides a program that fails now and then |
