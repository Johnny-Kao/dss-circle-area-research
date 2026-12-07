"""D2: explicit typed repository contract; no runtime capability assertion."""
from pathlib import Path
import runpy

base = Path(__file__).resolve().with_name("apply_rid_candidate_d.py")
runpy.run_path(str(base))

def edit(path, old, new):
    p = Path(path)
    s = p.read_text()
    assert s.count(old) == 1, (path, old[:100], s.count(old))
    p.write_text(s.replace(old, new, 1))

p = "pkg/rid/repos/subscription.go"
edit(p, """MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error)""", """MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error)

    // MaxSubscriptionCountForUpdate returns the maximum existing live count
    // among cells that gain a live subscription. Zero means none are added.
    // Implementations must use one backend timestamp for both expiry and counting.
    // Call within the same transaction as the update.
    MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error)""")
edit(p, """/* SubscriptionUpdateCapacity is a transaction-local capability. The Raft
   operation applies against the underlying memory repository. */
type SubscriptionUpdateCapacity interface {
    MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error)
}

""", "")

p = "pkg/rid/operations/subscription.go"
edit(p, """capacity, ok := repo.(repos.SubscriptionUpdateCapacity)
	if !ok {
		return nil, stacktrace.NewError("repository does not implement transaction-local subscription capacity")
	}
	count, err := capacity.MaxSubscriptionCountForUpdate(ctx, old, sub)""", """count, err := repo.MaxSubscriptionCountForUpdate(ctx, old, sub)""")

# Keep ordinary CRUD and existing count requests unchanged. The explicit
# read proposal makes the new interface implementable without local stale reads.
p = "interfaces/raft/rid/subscriptions.proto"
with Path(p).open("a") as f:
    f.write("""
message MaxSubscriptionCountForUpdateRepoCall {
    Subscription previous = 1;
    Subscription proposed = 2;
}
""")
p = "interfaces/raft/rid/payload.proto"
edit(p, "CountSubscriptionsRepoCall count_subscriptions_repo_call = 88;", """CountSubscriptionsRepoCall count_subscriptions_repo_call = 88;
        MaxSubscriptionCountForUpdateRepoCall max_subscription_count_for_update_repo_call = 89;""")
p = "pkg/rid/store/raftstore/subscriptions.go"
with Path(p).open("a") as f:
    f.write("""
func (r *repo) MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error) {
    previousPB, err := old.ToProto()
    if err != nil {
        return 0, stacktrace.Propagate(err, "failed to encode previous Subscription")
    }
    proposedPB, err := proposed.ToProto()
    if err != nil {
        return 0, stacktrace.Propagate(err, "failed to encode proposed Subscription")
    }
    return r.consensus.HandleReadPayload[int](ctx, operations.ProposalPayload(&ridpb.Payload{Payload: &ridpb.Payload_MaxSubscriptionCountForUpdateRepoCall{
        MaxSubscriptionCountForUpdateRepoCall: &ridpb.MaxSubscriptionCountForUpdateRepoCall{
            Previous: previousPB, Proposed: proposedPB,
        },
    }}))
}
""")
p = "pkg/rid/store/raftstore/store.go"
edit(p, "case *ridpb.Payload_CountSubscriptionsRepoCall:", """case *ridpb.Payload_MaxSubscriptionCountForUpdateRepoCall:
        req := payload.MaxSubscriptionCountForUpdateRepoCall
        previous, proposed := new(ridmodels.Subscription), new(ridmodels.Subscription)
        if err := previous.FromProto(req.GetPrevious()); err != nil {
            return nil, err
        }
        if err := proposed.FromProto(req.GetProposed()); err != nil {
            return nil, err
        }
        return r.Store.GetRepo().MaxSubscriptionCountForUpdate(ctx, previous, proposed)

    case *ridpb.Payload_CountSubscriptionsRepoCall:""")
