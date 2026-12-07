package sqlstore

import (
    "context"
    "fmt"
    "sync"
    "testing"
    "time"

    "github.com/golang/geo/s2"
    "github.com/google/uuid"
    dsserr "github.com/interuss/dss/pkg/errors"
    dssmodels "github.com/interuss/dss/pkg/models"
    ridmodels "github.com/interuss/dss/pkg/rid/models"
    "github.com/interuss/dss/pkg/rid/operations"
    "github.com/interuss/dss/pkg/sqlstore/params"
    "github.com/interuss/dss/pkg/timestamp"
    "github.com/interuss/stacktrace"
    "github.com/jonboulle/clockwork"
    "github.com/stretchr/testify/require"
)

func TestResearchSQLConcurrentUpdatesPreserveCapacity(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	now := fakeClock.Now()
	ctx = timestamp.NewContext(ctx, now)
	start := now.Add(-time.Minute)
	end := now.Add(time.Hour)
	owner := dssmodels.Owner("concurrent-update-at-limit")
	targetCell := s2.CellID(12494535901059219456)
	sourceCells := []s2.CellID{
		s2.CellID(12494535832339742720),
		s2.CellID(12494535866699481088),
	}
	targetCells := s2.CellUnion{targetCell}

	insert := func(cell s2.CellID) *ridmodels.Subscription {
		request, err := operations.NewInsertSubscriptionPayload(
			dssmodels.ID(uuid.NewString()), owner, "https://example.com/old", "test-locality",
			dssmodels.CellsVolume4D{Cells: s2.CellUnion{cell}, StartTime: &start, EndTime: &end}, true,
		)
		require.NoError(t, err)
		result, err := store.Transact(ctx, request)
		require.NoError(t, err)
		return result.(*operations.SubscriptionResult).Subscription
	}

	for range 9 {
		insert(targetCell)
	}
	sourceA := insert(sourceCells[0])
	sourceB := insert(sourceCells[1])

	update := func(sub *ridmodels.Subscription, url string) error {
		request, err := operations.NewUpdateSubscriptionPayload(
			sub.ID, owner, url, "test-locality", sub.Version,
			dssmodels.CellsVolume4D{Cells: targetCells, StartTime: &start, EndTime: &end}, true,
		)
		if err != nil {
			return err
		}
		_, err = store.Transact(ctx, request)
		return err
	}

	startUpdates := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, sub := range []*ridmodels.Subscription{sourceA, sourceB} {
		wg.Add(1)
		go func(sub *ridmodels.Subscription) {
			defer wg.Done()
			<-startUpdates
			results <- update(sub, "https://example.com/updated")
		}(sub)
	}
	close(startUpdates)
	wg.Wait()
	close(results)

	succeeded := 0
	rejected := 0
	for err := range results {
		if err == nil {
			succeeded++
			continue
		}
		if stacktrace.GetCode(err) == dsserr.Exhausted {
			rejected++
			continue
		}
		t.Fatalf("unexpected concurrent update error: %v", err)
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 1, rejected)

	repo, err := store.Interact(ctx)
	require.NoError(t, err)
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, targetCells, owner)
	require.NoError(t, err)
	require.Equal(t, 10, count)
}


// Benchmark ordinary successful updates through the real SQL transaction path.
// Setup, initial writes and cleanup are excluded from the timed region.
func BenchmarkResearchSQLSubscriptionUpdate(b *testing.B) {
    for _, mode := range []string{"same-cell", "expand-shrink"} {
        b.Run(mode, func(b *testing.B) {
            connect := params.GetConnectParameters()
            if connect.Host == "" || connect.Port == 0 {
                b.Skip("SQL datastore not configured")
            }
            fakeClock = clockwork.NewFakeClock()
            now := fakeClock.Now()
            ctx := timestamp.NewContext(context.Background(), now)
            store, err := newTestStore(ctx)
            require.NoError(b, err)
            b.Cleanup(func() {
                require.NoError(b, cleanUp(ctx, store))
                require.NoError(b, store.Shutdown(ctx))
            })
            require.NoError(b, cleanUp(ctx, store))
            owner := dssmodels.Owner("benchmark-update-"+mode)
            start := now.Add(-time.Minute)
            end := now.Add(time.Hour)
            source := s2.CellID(12494535832339742720)
            target := s2.CellID(12494535901059219456)
            insert := func(cell s2.CellID) *ridmodels.Subscription {
                request, err := operations.NewInsertSubscriptionPayload(
                    dssmodels.ID(uuid.NewString()), owner, "https://example.com/original", "test-locality",
                    dssmodels.CellsVolume4D{Cells: s2.CellUnion{cell}, StartTime: &start, EndTime: &end}, true)
                require.NoError(b, err)
                result, err := store.Transact(ctx, request)
                require.NoError(b, err)
                return result.(*operations.SubscriptionResult).Subscription
            }
            old := insert(source)
            for range 9 { insert(source) }
            if mode == "expand-shrink" {
                for range 9 { insert(target) }
            }
            b.ReportAllocs()
            b.ResetTimer()
            for i := 0; i < b.N; i++ {
                cells := s2.CellUnion{source}
                if mode == "expand-shrink" && i%2 == 0 {
                    cells = s2.CellUnion{source, target}
                }
                request, err := operations.NewUpdateSubscriptionPayload(
                    old.ID, owner, fmt.Sprintf("https://example.com/update-%d", i%2), "test-locality", old.Version,
                    dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: &end}, true)
                if err != nil { b.Fatal(err) }
                result, err := store.Transact(ctx, request)
                if err != nil { b.Fatal(err) }
                old = result.(*operations.SubscriptionResult).Subscription
            }
            b.StopTimer()
        })
    }
}
