# RID subscription update capacity — comparison of #2200, #2202 and a repository-clock alternative

This branch is a reproducible research harness for [InterUSS/dss#2200](https://github.com/interuss/dss/pull/2200) and the alternative proposed in [#2202](https://github.com/interuss/dss/pull/2202). It does not change upstream.

## Question

An update that does not increase the live subscription count in any cell should not be rejected solely because the owner already has ten subscriptions there. An update that adds a live subscription to a cell already at the limit must be rejected.

For this comparison, expiry follows the current repository semantics: an end time equal to the evaluation time is still counted. The existing RID time-range validation allows some updates whose resulting end time is already in the past. The expected behavior for such updates follows that existing contract, not a new claim about the ASTM specification.

## Candidates

| Candidate | Approach | Observed issue |
| --- | --- | --- |
| #2200 | Check newly occupied cells, using context time for expiry classification | Context time and SQL repository time can disagree; controlled tests reproduce incorrect decisions in both directions. |
| #2202 | Search subscriptions by owner and exclude the subscription being updated | An update whose resulting subscription remains expired can still be rejected at capacity, despite not adding a live subscription. |
| D | Determine newly occupied live cells and aggregate counts using the same backend timestamp | Passes the cases tested; adds a transaction-local repository capability. |

D uses the existing repository clock in SQL and the existing context/proposal timestamp in Memory Store (including Raft application). It does not attempt to unify the clocks across backends, change request time validation, or alter transaction commit behavior. Ordinary CRUD and existing create-path aggregation are unchanged. The capability is checked at runtime in the operation and fails closed if unavailable; this is a research prototype, not a proposed final interface contract.

## Reproducible evidence

All comparisons use upstream commit [`7f42a9c`](https://github.com/interuss/dss/commit/7f42a9cfe6d1362ae8069bc716dd55d3fb45c346).

- [Initial comparison of the two PRs](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/47791327066).
- [Clock and boundary regression comparison](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/47821526930): D passes all 37 memory and 16 SQL reported test entries (including parent and subtest entries). The comparison workflow is intentionally red because the other candidates fail selected cases.
- [Full QC, matched benchmark and concurrency](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/47824288358): all five jobs passed, including full Go unit tests, Go lint, CockroachDB unit tests and upstream local single-node and three-node Raft integration. All three candidates also pass 20 repetitions of the concurrent-update test; this checks transaction isolation, not a unique regression of the original bug.

### Selected SQL regression cases

| Case | #2200 | #2202 | D |
| --- | --- | --- | --- |
| Clock mismatch: unchanged renewal at capacity | FAIL | PASS | PASS |
| Request behind SQL: expired-to-live renewal at capacity | FAIL | PASS | PASS |
| Request ahead of SQL: previous end exactly at repository time | FAIL | PASS | PASS |
| New end exactly at repository time | PASS | PASS | PASS |
| New end just before repository time | PASS | FAIL | PASS |
| New end just after repository time | PASS | PASS | PASS |
| Request behind SQL: update remains expired | PASS | FAIL | PASS |
| Request ahead of SQL: proposed subscription is still live | FAIL | PASS | PASS |
| Request behind SQL: live-to-expired | PASS | PASS | PASS |
| Expired-to-expired update in a full cell | PASS | FAIL | PASS |

The deliberately controlled clock offsets test the logic, not the frequency or magnitude of clock differences in production.

### SQL benchmark

Same runner, same local CockroachDB v24.1.3, rotating candidate order, three rounds of 100 operations per scenario. Medians of round results; setup excluded.

| Metric | #2200 | #2202 | D |
| --- | ---: | ---: | ---: |
| Same-cell update (ms/op) | 3.637 | 5.168 | 3.644 |
| Same-cell allocated bytes/op | 6,013 | 13,439 | 6,008 |
| Alternating expand/shrink (ms/op) | 8.899 | 8.906 | 8.853 |
| Concurrent update test | 20/20 | 20/20 | 20/20 |

D reduces same-cell latency by about 29.5% and allocated bytes by about 55.3% relative to #2202 in this fixture. Expand/shrink latency is comparable. These are small, local benchmarks, not production throughput or tail-latency estimates.

## Relevant source and reproduction

- [D production change generator](research/apply_rid_candidate_d.py)
- [#2200 production patch](research/pr2200-production.patch)
- [#2202 production patch](research/pr2202-production.patch)
- [Clock/boundary tests](research/rid_subscription_candidate_d_clock_test.go)
- [SQL concurrency test and benchmarks](research/rid_subscription_final_sql_test.go)
- [Comparison workflow](.github/workflows/rid-subscription-candidate-d.yml)
- [Full QC workflow](.github/workflows/rid-subscription-final-qc.yml)

The workflows apply the candidate patches to a clean checkout of the pinned upstream revision, run the same fixtures and upload logs/diffs. Earlier circle-area research remains in the repository history; it is unrelated to this comparison.

## Scope

D is a validated alternative for discussion, not a request to adopt the interface as-is. The remaining tradeoff is whether the extra repository capability is justified by the expiry edge cases and the native aggregate's efficiency. The existing request timestamp is retained. No upstream PR is modified by this branch.
