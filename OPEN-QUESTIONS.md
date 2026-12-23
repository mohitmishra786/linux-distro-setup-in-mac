# Questions and decisions

## Decided by the maintainer, 2026-12-24

1. The repository is named `distrolab`. GitHub redirects the old address.
2. A distribution without the toolchain does not fail a run in which another one passed. When none could be tested, the status is 1. `--strict` makes "not available" a failure.
3. Ctrl-C gives the exit status 130.
4. There is one image per distribution and toolchain, and they share the C layer.
5. The issues are closed as `docs/issue-triage.md` proposed.
6. The first release of the command is v1.1.0. The tags v1.0.0 to v1.0.7 exist and the Go module proxy lists them, so a lower number would never be "latest". Extension releases use the tag prefix `extension-v`.

## Decided during the work

Each entry names the choice and the reason.
