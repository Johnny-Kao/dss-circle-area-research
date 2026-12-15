# RID subscription update capacity — candidate D

Review-only branch for [#2200](https://github.com/interuss/dss/pull/2200) and [#2202](https://github.com/interuss/dss/pull/2202). Base: `7f42a9cfe6d1362ae8069bc716dd55d3fb45c346`.

## Edge case

An owner has ten live subscriptions in a cell and another subscription that has expired. Updating the expired subscription so it remains expired does not increase the live count. The #2202 capacity check rejects the update, whereas D allows it and the live count remains ten. Existing DSS time validation permits this case; whether it should remain permitted is a question for maintainers, not a claim about ASTM.

See `TestResearchSQLExpiredToExpiredUpdateAtFullCell` and `TestMemoryStoreExpiredToExpiredUpdateAtFullCell`. The other tests cover ordinary updates, newly occupied cells, renewal and backend clock boundaries.

## Implementation

The first commit is the original candidate D production diff (four Go files, +70/-3); the second contains the corresponding regression tests and fake repository adjustment. D uses the same backend timestamp for expiry classification and capacity counting. It preserves native aggregation and the existing create path. The runtime capability is a research prototype; the final repository interface is open to discussion.

## Prior evidence (original research, not a new run on this branch)

- [Clock/boundary comparison](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/47821526930)
- [Full QC, Raft integration and benchmark](https://github.com/Johnny-Kao/dss-circle-area-research/actions/runs/47824288358)
- [Original research and benchmark details](https://github.com/Johnny-Kao/dss-circle-area-research/tree/research/rid-subscription-candidate-d)

| Local SQL benchmark | #2202 | D |
| --- | ---: | ---: |
| Same-cell update (ms/op) | 5.168 | 3.644 |
| Same-cell allocated bytes/op | 13,439 | 6,008 |
| Expand/shrink (ms/op) | 8.906 | 8.853 |

The benchmark is a controlled local fixture, not production throughput. No upstream branch or PR is modified by this review branch.
