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

## Now

- #27, the remaining distributions: 8 by default, 7 with `--on`.
- #28, macOS with Docker in Colima.
- #29, the release files.
- The branch `extension`, extension 2.0.0.

## Next

1. Release v1.1.0, Homebrew, Scoop, proof of `go install`
2. Extension 2.0.0, old scripts removed, then close #3 and #11
3. The GitHub Action
4. The page for underTheHoodOfExecutables, pull request only
5. Full CI and the final report

## Steps only the maintainer can do

1. Publish the extension on the VS Code Marketplace. This needs the maintainer's token.
