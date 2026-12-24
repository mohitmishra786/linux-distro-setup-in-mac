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

1. **The project** is the nearest directory with a `distrolab.toml` or a Git repository, else the file's own directory. Headers and modules are usually found inside it, and copying more would be slow.
2. **`diff` does not fail on differences** unless `--fail-on-difference` is given. Differences are what the user asked to see. Status 1 stays free for programs that fail.
3. **`check` uses the plain image**, without a compiler, because that is what a user of the program has.
4. **CentOS 7 is dropped.** Its support ended on 2024-06-30 and its package mirrors are gone. Rocky, AlmaLinux and Oracle Linux cover that family.
5. **Gentoo has only C and C++.** Its image holds GCC. Other compilers would have to be built from source, which takes far longer than a run should.
6. **Rolling releases have no end-of-life date.** Their base image is pinned, but the packages are those of the day the local image is built, because their mirrors keep no old versions.
7. **openSUSE Leap is pinned to 16.1** instead of `latest`, so that a new release is a visible change in this repository.
8. **The Homebrew formula and the Scoop manifest are not uploaded by the release workflow**, because this repository has no token for the other two. GoReleaser writes both files, and they are committed there by hand.
9. **A calling program stops a run by closing the standard input**, with `DISTROLAB_STOP_WITH_STDIN=1`. Windows has no signal for this, and it also works when the caller crashes.
10. **The extension has the checksums of the release built in.** A checksum file from the same place as the download would only show a damaged file, not a replaced one.
11. **The extension's old commands and settings have no replacement under the old names.** They stood for containers that no longer exist. Its changelog has a table.
12. **The GitHub Action has tags of its own, `action-v1`.** It holds the checksums of the release it installs, so it can only be written after that release, and a `v` tag would start another one.
13. **`code/` stays.** It holds the maintainer's sample programs, not part of the old scripts.
