"""Research-only candidate D: keep the native aggregate, use one backend clock."""
from pathlib import Path

def edit(path, old, new):
    p = Path(path)
    s = p.read_text()
    assert s.count(old) == 1, (path, old[:100], s.count(old))
    p.write_text(s.replace(old, new, 1))

p = "pkg/rid/repos/subscription.go"
with Path(p).open("a") as f:
    f.write("""
/* SubscriptionUpdateCapacity is a transaction-local capability. The Raft
   operation applies against the underlying memory repository. */
type SubscriptionUpdateCapacity interface {
    MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error)
}

// NewlyOccupiedSubscriptionCells uses the same time basis as the aggregate.
func NewlyOccupiedSubscriptionCells(now time.Time, old, proposed *ridmodels.Subscription) s2.CellUnion {
    if proposed.EndTime == nil || proposed.EndTime.Before(now) {
        return nil
    }
    if old.EndTime == nil || old.EndTime.Before(now) {
        return proposed.Cells
    }
    previous := make(map[s2.CellID]struct{}, len(old.Cells))
    for _, cell := range old.Cells {
        previous[cell] = struct{}{}
    }
    var added s2.CellUnion
    for _, cell := range proposed.Cells {
        if _, ok := previous[cell]; !ok {
            added = append(added, cell)
        }
    }
    return added
}
""")

p = "pkg/rid/operations/subscription.go"
edit(p, """if err := checkSubscriptionCount(ctx, repo, sub); err != nil {
		return nil, err
	}

	ret, err := repo.UpdateSubscription""", """capacity, ok := repo.(repos.SubscriptionUpdateCapacity)
	if !ok {
		return nil, stacktrace.NewError("repository does not implement transaction-local subscription capacity")
	}
	count, err := capacity.MaxSubscriptionCountForUpdate(ctx, old, sub)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to fetch subscription count, rejecting request")
	}
	if err := validateSubscriptionCount(sub.Owner, count); err != nil {
		return nil, err
	}

	ret, err := repo.UpdateSubscription""")
edit(p, """if count >= maxSubscriptionsPerArea {
		return stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.Exhausted, "Too many existing subscriptions in this area already"),
			"%s had %d subscriptions in the area", sub.Owner, count)""", """return validateSubscriptionCount(sub.Owner, count)
}

func validateSubscriptionCount(owner dssmodels.Owner, count int) error {
	if count >= maxSubscriptionsPerArea {
		return stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.Exhausted, "Too many existing subscriptions in this area already"),
			"%s had %d subscriptions in the area", owner, count)""")

p = "pkg/rid/store/memstore/subscriptions.go"
edit(p, 'ridmodels "github.com/interuss/dss/pkg/rid/models"', 'ridmodels "github.com/interuss/dss/pkg/rid/models"\n "github.com/interuss/dss/pkg/rid/repos"')
edit(p, """func (r *repo) MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {

	now := timestamp.MustFromContext(ctx)

	want := cellSet(cells)""", """func (r *repo) MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	return r.maxSubscriptionCountAt(timestamp.MustFromContext(ctx), cells, owner)
}

func (r *repo) MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error) {
	now := timestamp.MustFromContext(ctx)
	cells := repos.NewlyOccupiedSubscriptionCells(now, old, proposed)
	if len(cells) == 0 {
		return 0, nil
	}
	return r.maxSubscriptionCountAt(now, cells, proposed.Owner)
}

func (r *repo) maxSubscriptionCountAt(now time.Time, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	want := cellSet(cells)""")

p = "pkg/rid/store/sqlstore/subscriptions.go"
edit(p, 'ridmodels "github.com/interuss/dss/pkg/rid/models"', 'ridmodels "github.com/interuss/dss/pkg/rid/models"\n "github.com/interuss/dss/pkg/rid/repos"')
edit(p, """func (r *repo) MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	// TODO""", """func (r *repo) MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	return r.maxSubscriptionCountAt(ctx, r.clock.Now(), cells, owner)
}

func (r *repo) MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error) {
	now := r.clock.Now()
	cells := repos.NewlyOccupiedSubscriptionCells(now, old, proposed)
	if len(cells) == 0 {
		return 0, nil
	}
	return r.maxSubscriptionCountAt(ctx, now, cells, proposed.Owner)
}

func (r *repo) maxSubscriptionCountAt(ctx context.Context, now time.Time, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	// TODO""")
edit(p, "r.QueryRow(ctx, query, owner, r.clock.Now(), dssql.CellUnionToCellIds(cells))", "r.QueryRow(ctx, query, owner, now, dssql.CellUnionToCellIds(cells))")

p = "pkg/rid/operations/subscription_test.go"
with Path(p).open("a") as f:
    f.write("""
func (r *fakeSubscriptionRepo) MaxSubscriptionCountForUpdate(ctx context.Context, old, proposed *ridmodels.Subscription) (int, error) {
    cells := repos.NewlyOccupiedSubscriptionCells(timestamp.MustFromContext(ctx), old, proposed)
    if len(cells) == 0 {
        return 0, nil
    }
    return r.MaxSubscriptionCountInCellsByOwner(ctx, cells, proposed.Owner)
}
""")
