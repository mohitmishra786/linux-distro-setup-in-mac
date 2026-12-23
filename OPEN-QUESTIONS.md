# Open questions

Each question has a proposed answer. Work continues on that answer until it is changed.

1. **Should the repository be renamed to `distrolab`?** Proposed: yes, before release 0.2.0. The tool also runs on Linux, and GitHub redirects the old address. The Go module path contains the repository name, so a rename after the release would break `go install` for the old path.
2. **What is the exit status when a distribution lacks the toolchain?** Proposed: "not available" does not fail the run, as long as at least one distribution passed. When no distribution could be tested, the status is 1.
3. **What is the exit status after Ctrl-C?** Proposed: 130, the usual value for an interrupted program. The four planned values do not cover this case.
4. **One image per distribution, or one per distribution and toolchain?** Proposed: one per toolchain, sharing the C layer. Someone who only compiles C then does not download Rust and Go.
5. **May the issues in `docs/issue-triage.md` be closed as proposed?** The document gives a reason for each.
