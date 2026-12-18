package operations

import (
    "context"
    "fmt"
    "sort"
    "testing"

    "github.com/golang/geo/s2"
    dsserr "github.com/interuss/dss/pkg/errors"
    dssmodels "github.com/interuss/dss/pkg/models"
    ridmodels "github.com/interuss/dss/pkg/rid/models"
    "github.com/interuss/stacktrace"
    "github.com/stretchr/testify/require"
)

// researchLimitedSQLRepo reproduces SQL SearchSubscriptionsByOwner's LIMIT 10000
// in a deterministic admissible row ordering. This wrapper is test-only.
type researchLimitedSQLRepo struct {
    *fakeSubscriptionRepo
}
func (r *researchLimitedSQLRepo) SearchSubscriptionsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) ([]*ridmodels.Subscription, error) {
    matching, err := r.fakeSubscriptionRepo.SearchSubscriptionsByOwner(ctx, cells, owner)
    if err != nil { return nil, err }
    sort.Slice(matching, func(i, j int) bool {
        return matching[i].ID.String() < matching[j].ID.String()
    })
    if len(matching) > dssmodels.MaxResultLimit {
        return matching[:dssmodels.MaxResultLimit], nil
    }
    return matching, nil
}

func TestResearchSQLSearchLimitMustNotAllowFullCell(t *testing.T) {
    ctx := newTestContext()
    repo := &researchLimitedSQLRepo{fakeSubscriptionRepo: newFakeSubscriptionRepo()}
    owner := dssmodels.Owner("bob")
    origin := s2.CellIDFromLatLng(s2.LatLngFromDegrees(25.033, 121.5654)).Parent(13)
    cells := make(s2.CellUnion, 0, 2002)

    // 2000 distinct cells with 5 live subscriptions each, all below the per-cell limit.
    add := func(i int, cell s2.CellID) *ridmodels.Subscription {
        sub := &ridmodels.Subscription{
            ID: dssmodels.ID(fmt.Sprintf("00000000-0000-0000-0000-%012d", i)),
            Owner: owner,
            CellsVolume4D: dssmodels.CellsVolume4D{
                Cells: s2.CellUnion{cell}, StartTime: &startTime, EndTime: &endTime,
            },
        }
        stored, err := repo.fakeSubscriptionRepo.InsertSubscription(ctx, sub)
        require.NoError(t, err)
        return stored
    }
    current := origin
    for i := 0; i < 2000; i++ {
        cells = append(cells, current)
        for k := 0; k < 5; k++ { add(i*5+k, current) }
        current = current.Next()
    }

    fullCell := current
    cells = append(cells, fullCell)
    for k := 0; k < 10; k++ { add(10000+k, fullCell) }
    oldCell := fullCell.Next()
    target := add(10010, oldCell)

    // A request covering the first 2000 cells plus the full cell returns
    // 10,010 rows; under SQL LIMIT without ORDER BY the full cell's 10 rows
    // may be omitted entirely. None of the first 2000 cells is at capacity.
    target.Cells = cells
    matching, err := repo.SearchSubscriptionsByOwner(ctx, target.Cells, owner)
    require.NoError(t, err)
    require.Len(t, matching, dssmodels.MaxResultLimit)
    raw, rawErr := repo.fakeSubscriptionRepo.SearchSubscriptionsByOwner(ctx, target.Cells, owner)
    require.NoError(t, rawErr)
    fullSeen := 0
    for _, row := range matching { if row.Cells[0] == fullCell { fullSeen++ } }
    t.Logf("raw=%d, limited=%d, full_seen=%d, first_id=%s, last_id=%s, distinct_cells=%d", len(raw), len(matching), fullSeen, matching[0].ID, matching[len(matching)-1].ID, len(cells))
    require.Zero(t, fullSeen, "reproduce a legal SQL result ordering that hides the full cell")
    controlTarget := *target
    _, controlErr := updateSubscription(ctx, repo.fakeSubscriptionRepo, &controlTarget)
    require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(controlErr),
        "unlimited repository control must reject the update")

    _, err = updateSubscription(ctx, repo, target)
    t.Logf("matching=%d, fullCell=%d, update_error=%v", len(matching), fullCell, err)
    require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err),
        "SQL-limit truncation let an update occupy a cell already at 10 live subscriptions")
}

