package sqlstore

import (
    "context"
    "testing"
    "time"

    "github.com/golang/geo/s2"
    "github.com/google/uuid"
    dssmodels "github.com/interuss/dss/pkg/models"
    ridmodels "github.com/interuss/dss/pkg/rid/models"
    "github.com/interuss/dss/pkg/rid/operations"
    "github.com/interuss/dss/pkg/timestamp"
    "github.com/stretchr/testify/require"
)

// When the request timestamp is ahead of the SQL clock, an unchanged live
// subscription must not be mistaken for a new capacity allocation.
func TestResearchSQLClockBasisForUnchangedUpdate(t *testing.T) {
    store, cleanup := setUpStore(context.Background(), t)
    defer cleanup()
    now := fakeClock.Now()
    ctx := timestamp.NewContext(context.Background(), now)
    owner := dssmodels.Owner("research-clock-basis")
    cells := s2.CellUnion{12494535901059219456}
    start := now.Add(-time.Minute)
    end := now.Add(time.Minute)
    longEnd := now.Add(time.Hour)
    var old *ridmodels.Subscription
    for i := 0; i < 10; i++ {
        expires := &longEnd
        if i == 0 { expires = &end }
        request, err := operations.NewInsertSubscriptionPayload(
            dssmodels.ID(uuid.NewString()), owner, "https://example.com/live", "test-locality",
            dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: expires}, true)
        require.NoError(t, err)
        result, err := store.Transact(ctx, request)
        require.NoError(t, err)
        if i == 0 { old = result.(*operations.SubscriptionResult).Subscription }
    }
    later := timestamp.NewContext(context.Background(), now.Add(2*time.Minute))
    request, err := operations.NewUpdateSubscriptionPayload(
        old.ID, owner, "https://example.com/updated", "test-locality", old.Version,
        dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: &longEnd}, true)
    require.NoError(t, err)
    _, err = store.Transact(later, request)
    require.NoError(t, err, "the SQL clock still considers the old subscription live; no additional slot is needed")
    repo, err := store.Interact(ctx)
    require.NoError(t, err)
    count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
    require.NoError(t, err)
    require.Equal(t, 10, count)
}
