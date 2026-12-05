# RID Subscription Update Limit — Upstream Baseline

## Repository model

`Johnny-Kao/dss-circle-area-research` is a standalone research harness, not a GitHub fork of `interuss/dss` (`fork=false`). It has no upstream-tracking branch to merge or rebase. The research branch therefore keeps its own history and tests a fresh checkout of the upstream repository in GitHub Actions.

Do not merge the upstream DSS history into this harness repository. The CI workflow pins one upstream commit and runs the research tests against that exact source revision.

## Baseline observed on 2026-12-06

- Upstream repository: `https://github.com/interuss/dss`
- Upstream branch: `master`
- Upstream commit: `e6eefad05e33957bf86d80eef9f7ae0d42001fbe`
- Commit date: 2026-12-04
- Upstream Go directive: `go 1.27.4`
- Research branch: `research/rid-subscription-update-limit-upstream-2026-12-06`

The workflow resolves `master` once at run start and uses that same SHA for both the Memory Store/unit and CockroachDB jobs. The recorded SHA in the Actions run is authoritative if upstream advances after this baseline note was written.

## Compatibility refresh

The current upstream model embeds `dssmodels.CellsVolume4D` by value in `ridmodels.Subscription`. Earlier research tests and the patch injector used pointer-based assignments and were not compatible with the current model. The updated test harness uses the current value-based model.

The research-only patch is applied inside a disposable upstream checkout in the runner. No production DSS source file is committed to this research repository.

## Acceptance gates

1. Untouched upstream RED for same-cell URL updates at the 10-subscription cap.
2. Untouched upstream RED for updates that remain expired.
3. Memory Store GREEN for same-cell updates, movement into full cells, expansion into full cells, expired renewal, and still-expired updates.
4. CockroachDB GREEN for the equivalent transaction-level cases, including time-window changes.
5. `make test-go-units`.
6. `make go-lint`.
7. `make test-go-units-crdb`.

A result is valid only when the RED logs show the expected assertion failures rather than compile, setup, or database-infrastructure failures, and both QC targets run against the same pinned upstream commit.
