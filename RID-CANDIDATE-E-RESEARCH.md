# Candidate E investigation — research only

Base: `7f42a9cfe6d1362ae8069bc716dd55d3fb45c346`. This branch contains the previously published #2202 implementation as a comparison control, not a new proposed production fix.

## Acceptance criteria

Preserve current expiry semantics and the independent clocks of the memory and SQL repositories; classify and count using a single backend timestamp; do not reject updates that add no live occupancy solely on capacity grounds; keep transaction semantics and the create path unchanged; prefer less code and lower maintenance cost than D.

## Feasibility review

- An operations-only expiry guard would use the request clock instead of the SQL repository clock. This cannot satisfy the existing clock-boundary contract. Do not adopt it.
- Adding a separate repository clock or expiry call and then invoking SearchSubscriptionsByOwner would not guarantee a common observation time. Do not adopt it.
- A repository-local search for the proposed update could use a single timestamp, but requires a new capability and backend changes, while retaining the materialization cost and result-limit semantics of the search API. It is not demonstrably simpler than D's aggregate.
- Moving capacity checks into ordinary UpdateSubscription would change the existing repository write contract and its callers. Keep that out of this fix.
- The existing D2 research branch explores a typed repository contract with Raft support. That is a separate architecture decision, not part of this comparison.

Current conclusion: no smaller candidate has yet been identified that meets the acceptance criteria. Keep #2202 as the control and D as the validated research alternative, pending maintainers' decision on the expired-update contract.

## Validation

The same regression fixtures as the clean D review branch are copied directly into the Go packages. The branch-specific workflow compares exact snapshots on isolated runners using a local test database. A failing control is research evidence, not a candidate ready for submission. No upstream writes, PRs or comments.
