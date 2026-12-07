package sqlstore

import (
    "context"
    "testing"
    "time"

    "github.com/golang/geo/s2"
    "github.com/google/uuid"
    dsserr "github.com/interuss/dss/pkg/errors"
    dssmodels "github.com/interuss/dss/pkg/models"
    ridmodels "github.com/interuss/dss/pkg/rid/models"
    "github.com/interuss/dss/pkg/rid/operations"
    "github.com/interuss/dss/pkg/timestamp"
    "github.com/interuss/stacktrace"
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

 // Exercise the same repository-time contract on all three implementations.
 // Freeze the SQL clock at a whole second to keep the database's timestamp
 // precision from obscuring the inclusive expiry boundary.
func TestResearchSQLClockDirectionAndBoundary(t *testing.T) {
    cases := []struct {
        name string
        requestOffset time.Duration
        oldEnd time.Duration
        newEnd time.Duration
        wantRejected bool
        wantCount int
    }{
        {"request-behind-store-renewal", -2*time.Minute, -time.Minute, time.Hour, true, 10},
        {"request-ahead-store-old-at-boundary", time.Minute, 0, time.Hour, false, 10},
        {"new-end-at-boundary", 0, -time.Minute, 0, true, 10},
        {"new-end-before-boundary", 0, -time.Minute, -time.Microsecond, false, 10},
        {"new-end-after-boundary", 0, -time.Minute, time.Microsecond, true, 10},
        {"request-behind-store-still-expired", -2*time.Minute, -time.Minute, -30*time.Second, false, 10},
        {"request-ahead-store-proposed-still-live", 2*time.Minute, -time.Minute, time.Minute, true, 10},
        {"request-behind-store-live-to-expired", -2*time.Minute, time.Minute, -30*time.Second, false, 9},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            store, cleanup := setUpStore(context.Background(), t)
            defer cleanup()
            fakeClock.Advance(time.Second - time.Duration(fakeClock.Now().Nanosecond()))
            now := fakeClock.Now()
            ctx := timestamp.NewContext(context.Background(), now)
            owner := dssmodels.Owner("research-clock-boundary")
            cells := s2.CellUnion{12494535901059219456}
            start := now.Add(-3*time.Minute)
            oldEnd := now.Add(tc.oldEnd)
            liveEnd := now.Add(time.Hour)
            repo, err := store.Interact(ctx)
            require.NoError(t, err)
            old, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
                ID: dssmodels.ID(uuid.NewString()), Owner: owner,
                URL: "https://example.com/old", Writer: "test-locality",
                CellsVolume4D: dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: &oldEnd},
            })
            require.NoError(t, err)
            require.NotNil(t, old)
            peers := 10
            if tc.oldEnd >= 0 { peers = 9 }
            for i := 0; i < peers; i++ {
                request, err := operations.NewInsertSubscriptionPayload(
                    dssmodels.ID(uuid.NewString()), owner, "https://example.com/live", "test-locality",
                    dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: &liveEnd}, true)
                require.NoError(t, err)
                _, err = store.Transact(ctx, request)
                require.NoError(t, err)
            }
            count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
            require.NoError(t, err)
            require.Equal(t, 10, count, "fixture must begin at the SQL clock's capacity limit")

            requestCtx := timestamp.NewContext(context.Background(), now.Add(tc.requestOffset))
            newStart := now.Add(-2*time.Minute)
            newEnd := now.Add(tc.newEnd)
            request, err := operations.NewUpdateSubscriptionPayload(
                old.ID, owner, "https://example.com/updated", "test-locality", old.Version,
                dssmodels.CellsVolume4D{Cells: cells, StartTime: &newStart, EndTime: &newEnd}, true)
            require.NoError(t, err)
            _, err = store.Transact(requestCtx, request)
            if tc.wantRejected {
                require.Error(t, err, "capacity-increasing update must be rejected")
                require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))
            } else {
                require.NoError(t, err, "update without new live capacity must be admitted")
            }
            count, err = repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
            require.NoError(t, err)
            require.Equal(t, tc.wantCount, count)
        })
    }
}
