# InterUSS DSS #2202 — RID capacity count false acceptance under SQL result limit

Date: 2026-12-19 (Taiwan)  
Research repo: `Johnny-Kao/dss-circle-area-research`  
Research branch: `research/rid-subscription-2202-search-limit`  
Upstream PR: https://github.com/interuss/dss/pull/2202  
Frozen tested code: `Orbitalize/dss` `subfixes` HEAD `e957af951a320e8ac6974b7c1d4c76874f761d9b`.

## Status

**RED reproduced with a real CockroachDB v24.1.3 backend, production RID SQL store and production #2202 operation handler.** The geo request covers a valid S2 level-13 area, accepted by the same `geo.Covering` routine used by the RID v2 API. No upstream changes have been made.

## Root cause

`SearchSubscriptionsByOwner` (SQL store) limits returned results to `dssmodels.MaxResultLimit = 10000`, without `ORDER BY`. `#2202` uses the returned *list* to enforce the 10 live subscriptions per cell capacity invariant. The preexisting aggregate `MaxSubscriptionCountInCellsByOwner` does not truncate at 10000.

The memory store instead reports an error when the result set exceeds 10000. Therefore SQL and memory store behavior diverges.

## Real CockroachDB reproduction

The file `research/rid_subscription_pr2202_sql_actual_backend_test.go` contains a standalone `TestResearchSQLSearchLimitActualBackend` for injection into `pkg/rid/store/sqlstore` of the tested upstream commit.

- Geo/API boundary: rectangle latitude 24.82..25.24, longitude 121.31..121.81, accepted by `geo.Covering` (2500 km² area cap); generates **1801** S2 level-13 cells.
- First **1667** of those cells contain **6** live subscriptions each = **10002** records, with no cell full.
- One other cell contains **10** live subscriptions = full.
- Requested update covers all **1801** cells. It moves an existing subscription outside the area into them.
- **10012** existing live subscriptions match the geography. The SQL repository returns **10000** due to its limit, omitting all **10** rows in the full cell in the observed database query plan.
- Independent aggregate count for the full cell returns **10** (correct).
- The `store.Transact` update using the actual #2202 operation handler **returns nil error**, although that cell was already at capacity.
- A second aggregate count of the same full cell **after** the update returns **11**, confirming the database state actually violates the 10-per-cell capacity limit.
- The assertion requiring `dsserr.Exhausted` fails intentionally (RED).

Observed test output:
```text
real_sql: API_covering_cells=1801 matches=10000 full_cell_seen=0 total_rows=10012 full_cell_count=10
real_sql: update_err=<nil>, error_code=65535
real_sql: full_cell_count_after_update=11
expected: dsserr.Exhausted (0x6)
actual:   no error
--- FAIL: TestResearchSQLSearchLimitActualBackend
```

Environment: native macOS arm64, Go 1.27.3, CockroachDB Docker v24.1.3, upstream SQL migrations to 4.1.0 applied. Only the **isolated local checkout's** go.mod declaration was downgraded from 1.27.4 to 1.27.3 to use locally available Go; no production logic was changed or pushed.

## How to reproduce

1. Check out upstream `e957af951a320e8ac6974b7c1d4c76874f761d9b`.
2. Copy `research/rid_subscription_pr2202_sql_actual_backend_test.go` into `pkg/rid/store/sqlstore` as `rid_subscription_search_limit_sql_research_test.go`.
3. Start an isolated CockroachDB 24.1.3; apply `build/db_schemas/rid` migrations, using `cmds/db-manager`.
4. Run:
```sh
go test -count=1 -v ./pkg/rid/store/sqlstore \
  -run '^TestResearchSQLSearchLimitActualBackend$' \
  --datastore_host localhost --datastore_port 26257 \
  --datastore_ssl_mode disable --datastore_user root
```

The test is expected to fail at the specific capacity rejection assertion. The test's normal setup/cleanup runs in the isolated RID SQL test store.

## Confidence and limitations

- **Confirmed:** actual SQL store truncation and actual operation-level capacity false acceptance; not a mock.
- **Confirmed:** polygon passes `geo.Covering` used by normal API requests; approximately 1801 level-13 cells under the area cap.
- **Not claimed:** a full live HTTP authentication/authorization request was made, or a deployed DSS pool was attacked.
- **Not claimed:** all SQL plans will return the same row subset. The actual observed Cockroach query plan did.
- **Not claimed:** the issue affects normal small-data deployments; requires at least >10000 matching records for one owner across the requested geography.
- Existing #2202 3 regression tests remain PASS.
- This is not a second cleanup/eviction path; it is a limited-search/count mismatch.

## Proposed next communication

The independent GitHub Actions run has now confirmed the same RED. The evidence is ready to share with the maintainer after deciding on the most concise comment. Avoid reopening debate about updating expired records unless specifically asked.

## Independent GitHub Actions confirmation

- Workflow: [CockroachDB real SQL operation RED](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/50331391614)
- Run #50331391614: **SUCCESS**. Expected RED identified; setup and migrations successful; test fails on the intended capacity assertion, and workflow classifies this correctly as a reproduced bug rather than a CI failure.
- Actual runner log:
```text
real_sql: API_covering_cells=1801 matches=10000 full_cell_seen=0 total_rows=10012 full_cell_count=10
real_sql: update_err=<nil>, error_code=65535
real_sql: full_cell_count_after_update=11
CONFIRMED RED: production #2202 update accepts full cell after bounded SQL search
```
- The run checks out the frozen maintainer revision `e957af95`, applies no changes to production source, uses CockroachDB 24.1.3 plus current RID migrations, then uploads the failure log.
