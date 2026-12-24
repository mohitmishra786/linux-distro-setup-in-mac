# Progress

## Decisions that govern the work

- Everything runs in GitHub Actions. Nothing is built, tested or started on a laptop.
- One pull request per step. Merge when every check passes. No failing or skipped check, no weakened test.
- The command is released as v1.1.0, the extension as `extension-v2.0.0`.
- `go install ...@latest` is proved in Actions after the release.
- macOS with a real engine is tried on `macos-15-intel`. If that cannot work, the README says that macOS is tested only with a stand-in engine.
- Steps that need an account or token this repository does not have go on the list below, and the work continues.
- Other choices are in `OPEN-QUESTIONS.md`.

## Done

1. The 13 faults of version 1.0.7 reproduced, `docs/v1-faults.md`.
2. `run`, `list` and `clean`, #22.
3. Repository renamed, `--strict`, 13 of 16 issues closed, #23.
4. `diff`, `distrolab.toml`, Markdown and JUnit output, #24.
5. `check`, #25.
6. `doctor` and the troubleshooting guide, #26. Issue #9 closed.
7. The smaller images of #1.
8. All 15 distributions: 8 by default, 7 with `--on`, #27.
9. The release files, #29, and [v1.1.0](https://github.com/mohitmishra786/distrolab/releases/tag/v1.1.0) with its Homebrew formula and Scoop manifest. The workflow "Install" installs it with `go install ...@latest`, Homebrew, Scoop and from the archives.
10. The GitHub Action, #31, tags `action-v1` and `action-v1.0.0`.
11. The extension as a client of the command, old scripts and Compose file removed, #30, and [extension-v2.0.0](https://github.com/mohitmishra786/distrolab/releases/tag/extension-v2.0.0). Issues #3 and #11 closed.
12. macOS with Docker in Colima on `macos-15-intel`, #28.
13. The page for underTheHoodOfExecutables, [pull request 3](https://github.com/mohitmishra786/underTheHoodOfExecutables/pull/3) there.

## Next

Nothing is in progress. Two corrections on `main` are not in a release yet: the README inside the archives of v1.1.0 describes the old Compose setup, and `diff` introduces its links with "What the distributions say about their compiler's defaults", which some of the linked pages do not cover. The notes for 1.1.1 are in `docs/releases/v1.1.1.md`.

## Steps only the maintainer can do

1. Publish the extension on the VS Code Marketplace. This needs the maintainer's token.
2. Merge the pull request in underTheHoodOfExecutables, and allow GitHub Actions to create pull requests there.
3. Decide about v1.1.1.
