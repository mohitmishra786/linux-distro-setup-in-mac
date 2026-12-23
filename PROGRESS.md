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
2. `run`, `list` and `clean` for four distributions, #22.
3. Repository renamed, 13 of 16 issues closed.

## Now

`--strict` and the new module path.

## Next

1. `diff`, `distrolab.toml`, Markdown and JUnit output
2. `check`
3. `doctor` and the troubleshooting guide, then close #9
4. The remaining distributions, and macOS with a real engine
5. Release v1.1.0, Homebrew, Scoop, proof of `go install`
6. Extension 2.0.0, remove the old scripts, then close #3 and #11
7. The GitHub Action
8. The page for underTheHoodOfExecutables, pull request only
9. Full CI and the final report

## Steps only the maintainer can do

None so far.
