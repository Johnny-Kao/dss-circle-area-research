# RID subscription update: search result-limit regression (#2202)

Date: 2026-12-19 (Asia/Taipei)  
Scope: **independent research only** in Johnny-Kao/dss-circle-area-research. No upstream PR update.

## Source and baseline

- Upstream proposal: https://github.com/interuss/dss/pull/2202
- Tested source: Orbitalize/dss `subfixes`, commit `e957af951a320e8ac6974b7c1d4c76874f761d9b`.
- Production logic: `pkg/rid/operations/subscription.go` uses `SearchSubscriptionsByOwner` then counts returned subscriptions per cell, ignoring the subscription being updated.
- SQL repository: `pkg/rid/store/sqlstore/subscriptions.go` implements `SearchSubscriptionsByOwner` with `LIMIT $4`, with `$4 = dssmodels.MaxResultLimit = 10000`. It does not specify `ORDER BY`.
- Memory repository: `pkg/rid/store/memstore/subscriptions.go` returns an error if matches exceed 10000.

## Reproduction (SQL-limit-equivalent repository)

The attached test (`research/rid_subscription_pr2202_search_limit_test.go`) uses the **production #2202 operation function** and existing test fake, wrapped by a repository implementation that reproduces the SQL search's 10000-row limit with one explicitly chosen, SQL-permitted row ordering.

- Existing same-owner subscriptions: 10,000 distributed across 2,000 distinct level-13 S2 cells (5 live subscriptions per cell).
- One additional level-13 cell has 10 live subscriptions and is at the capacity limit.
- An existing subscription outside those queried cells is updated to cover all 2,001 cells.
- Total matching rows: **10,010**.
- SQL-equivalent limit returns **10,000** rows; the full cell's 10 rows do not appear in that valid result ordering.
- Control with unlimited repository: **correctly returns `Exhausted`**.
- Actual #2202 operation with SQL-equivalent bounded search: **returns `nil` error and allows the update**, violating the intended 10-per-cell limit.
- Existing #2202 regression test `TestUpdateSubscriptionCountLimit`: **passes**.

The failing assertion is intentional: this is a regression proof (RED), not a proposed production patch.

### Captured test output

```text
raw=10010, limited=10000, full_seen=0, distinct_cells=2001
update_error=<nil>
expected: dsserr.Exhausted (0x6)
actual:   no error (0xffff from GetCode)
--- FAIL: TestResearchSQLSearchLimitMustNotAllowFullCell
--- PASS: TestUpdateSubscriptionCountLimit (including all three subtests)
```

### Reproduce

Place `research/rid_subscription_pr2202_search_limit_test.go` in an independent checkout of upstream commit `e957af95` as `pkg/rid/operations/subscription_search_limit_research_test.go`.

```sh
go test ./pkg/rid/operations -run 'TestResearchSQLSearchLimitMustNotAllowFullCell|TestUpdateSubscriptionCountLimit' -count=1 -v
```

Execution environment: macOS arm64, local Go 1.27.3. The isolated checkout's `go.mod` toolchain declaration was changed **locally only** from 1.27.4 to 1.27.3 to permit testing; no production Go code was modified.

## Interpretation and remaining work

- This proves a **feasible algorithmic false acceptance** for any SQL result ordering that omits the already-full cell after truncation. Since SQL specifies no ordering, such truncation is permitted. It does **not** show that CockroachDB will consistently return precisely that ordering.
- This is a **simulation of the SQL LIMIT contract** using the real production operation, **not** a CockroachDB integration run. Direct CockroachDB regression and a request-geography reachability check remain outstanding.
- The mechanism does not add a second cleanup or deletion path. `SearchSubscriptionsByOwner` filters expired entries at read time; separate eviction handles physical deletion.
- The minimal design concern is that a **bounded result-list query** has replaced the **aggregate count query** for enforcing a safety invariant. A query limit designed for search results is not equivalent to an exhaustive count.
- Do not describe this as confirmed in-production exploitability or a universal failure; prioritize a real SQL integration test before asking the maintainer to change implementation.

## Prior related research

- `research/rid-subscription-pr2200-vs-pr2202`
- `research/rid-subscription-candidate-d`
- `research/rid-subscription-candidate-d2`
