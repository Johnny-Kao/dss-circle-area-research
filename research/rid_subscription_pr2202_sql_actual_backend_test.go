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

// Run against a real CockroachDB store. Verify whether SQL LIMIT 10000 in
// SearchSubscriptionsByOwner loses the already-full cell in practice.
// Any returned order is legitimate because upstream SQL specifies no ORDER BY.
func TestResearchSQLSearchLimitActualBackend(t *testing.T) {
    ctx := timestamp.NewContext(context.Background(), time.Now())
    store, clean := setUpStore(ctx, t)
    defer clean()
    owner := dssmodels.Owner("dss-search-limit-research")
    start := time.Now().Add(-time.Minute)
    end := time.Now().Add(time.Hour)

    original := s2.CellIDFromLatLng(s2.LatLngFromDegrees(25.033, 121.5654)).Parent(13)
    cell := original
    requestCells := make(s2.CellUnion, 0, 2001)
    bulkCells := make([]int64, 0, 2000)
    for i := 0; i < 2000; i++ {
        requestCells = append(requestCells, cell)
        bulkCells = append(bulkCells, int64(cell))
        cell = cell.Next()
    }
    fullCell := cell
    requestCells = append(requestCells, fullCell)
    oldCell := fullCell.Next()

    // Fast bulk seed of 10,000 valid live subscriptions, only 5 per cell.
    // UUIDs are low-sorted so a primary-key scan can omit later full-cell rows.
    _, err := store.Pool.Exec(ctx, `
        WITH numbered AS (
            SELECT cell_id, row_number() OVER (ORDER BY cell_id)-1 AS idx
            FROM unnest($1::INT8[]) AS t(cell_id)
        )
        INSERT INTO subscriptions
            (id, owner, url, notification_index, cells, starts_at, ends_at, writer, updated_at)
        SELECT
            ('00000000-0000-0000-0000-' || lpad((idx*5+n)::STRING, 12, '0'))::UUID,
            $2, 'https://example.org/sub', 0, ARRAY[cell_id], $3, $4, 'research', now()
        FROM numbered CROSS JOIN generate_series(0,4) AS s(n)
    `, bulkCells, string(owner), start, end)
    require.NoError(t, err, "bulk seed 10k below-cap subscriptions")

    // Seed the only full cell with 10 live subscriptions.
    _, err = store.Pool.Exec(ctx, `
        INSERT INTO subscriptions
            (id, owner, url, notification_index, cells, starts_at, ends_at, writer, updated_at)
        SELECT
            ('00000000-0000-0000-0000-' || lpad((10000+n)::STRING, 12, '0'))::UUID,
            $1, 'https://example.org/full', 0, ARRAY[$2::INT8], $3, $4, 'research', now()
        FROM generate_series(0,9) AS s(n)
    `, string(owner), int64(fullCell), start, end)
    require.NoError(t, err, "seed 10 records in full cell")

    repo, err := store.Interact(ctx)
    require.NoError(t, err)
    n, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, s2.CellUnion{fullCell}, owner)
    require.NoError(t, err)
    require.Equal(t, 10, n)

    current, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
        ID: dssmodels.ID(uuid.NewString()), Owner: owner,
        URL: "https://example.org/target", Cells: s2.CellUnion{oldCell},
        StartTime: &start, EndTime: &end,
    })
    require.NoError(t, err)

    matched, err := repo.SearchSubscriptionsByOwner(ctx, requestCells, owner)
    require.NoError(t, err)
    fullSeen := 0
    for _, s := range matched {
        for _, c := range s.Cells {
            if c == fullCell { fullSeen++ }
        }
    }
    t.Logf("real_sql: matches=%d full_cell_seen=%d total_rows=10010 full_cell_count=%d", len(matched), fullSeen, n)

    req, err := operations.NewUpdateSubscriptionPayload(
        current.ID, owner, current.URL, "research", current.Version,
        dssmodels.CellsVolume4D{Cells: requestCells, StartTime: &start, EndTime: &end}, true)
    require.NoError(t, err)
    _, err = store.Transact(ctx, req)
    t.Logf("real_sql: update_err=%v, error_code=%v", err, stacktrace.GetCode(err))
    require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err),
        "invariant violation: updated subscription entered a cell with 10 existing live subscriptions")
}

