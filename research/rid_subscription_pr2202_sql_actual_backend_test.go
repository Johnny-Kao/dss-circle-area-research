package sqlstore

import (
    "context"
    "testing"
    "time"

    "github.com/golang/geo/s2"
    "github.com/google/uuid"
    dsserr "github.com/interuss/dss/pkg/errors"
    "github.com/interuss/dss/pkg/geo"
    dssmodels "github.com/interuss/dss/pkg/models"
    ridmodels "github.com/interuss/dss/pkg/rid/models"
    "github.com/interuss/dss/pkg/rid/operations"
    "github.com/interuss/dss/pkg/timestamp"
    "github.com/interuss/stacktrace"
    "github.com/stretchr/testify/require"
)

// Real CockroachDB test for #2202. All update cells are derived from a valid
// polygon by the same geo.Covering routine used by the API, with area <=2500km².
// The only cell at capacity is not returned if SQL LIMIT 10000 cuts the results.
func TestResearchSQLSearchLimitActualBackend(t *testing.T) {
    ctx := timestamp.NewContext(context.Background(), time.Now())
    store, clean := setUpStore(ctx, t)
    defer clean()
    owner := dssmodels.Owner("dss-search-limit-research")
    start := time.Now().Add(-time.Minute)
    end := time.Now().Add(time.Hour)

    polygon := []s2.Point{
        s2.PointFromLatLng(s2.LatLngFromDegrees(24.82,121.31)),
        s2.PointFromLatLng(s2.LatLngFromDegrees(24.82,121.81)),
        s2.PointFromLatLng(s2.LatLngFromDegrees(25.24,121.81)),
        s2.PointFromLatLng(s2.LatLngFromDegrees(25.24,121.31)),
    }
    requestCells, err := geo.Covering(polygon)
    require.NoError(t, err, "API polygon must pass 2500 km² validation")
    require.GreaterOrEqual(t, len(requestCells), 1668)
    seedCells := make([]int64, 0, 1667)
    for _, c := range requestCells[:1667] { seedCells = append(seedCells, int64(c)) }
    fullCell := requestCells[1667]
    oldCell := s2.CellIDFromLatLng(s2.LatLngFromDegrees(35.68,139.76)).Parent(13)

    // 1,667 level-13 cells with 6 subscriptions each, none at cap (10,002).
    _, err = store.Pool.Exec(ctx, `
        WITH numbered AS (
            SELECT cell_id, row_number() OVER (ORDER BY cell_id)-1 AS idx
            FROM unnest($1::INT8[]) AS t(cell_id)
        )
        INSERT INTO subscriptions
            (id, owner, url, notification_index, cells, starts_at, ends_at, writer, updated_at)
        SELECT
            ('00000000-0000-0000-0000-' || lpad((idx*6+n)::STRING, 12, '0'))::UUID,
            $2, 'https://example.org/sub', 0, ARRAY[cell_id], $3, $4, 'research', now()
        FROM numbered CROSS JOIN generate_series(0,5) AS s(n)
    `, seedCells, string(owner), start, end)
    require.NoError(t, err, "bulk seed 10,002 below-cap subscriptions")

    // Exactly 10 live subscriptions in a different cell (at cap).
    _, err = store.Pool.Exec(ctx, `
        INSERT INTO subscriptions
            (id, owner, url, notification_index, cells, starts_at, ends_at, writer, updated_at)
        SELECT
            ('00000000-0000-0000-0000-' || lpad((10002+n)::STRING, 12, '0'))::UUID,
            $1, 'https://example.org/full', 0, ARRAY[$2::INT8], $3, $4, 'research', now()
        FROM generate_series(0,9) AS s(n)
    `, string(owner), int64(fullCell), start, end)
    require.NoError(t, err, "seed full cell")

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
        for _, c := range s.Cells { if c == fullCell { fullSeen++ } }
    }
    t.Logf("real_sql: API_covering_cells=%d matches=%d full_cell_seen=%d total_rows=10012 full_cell_count=%d", len(requestCells), len(matched), fullSeen, n)

    req, err := operations.NewUpdateSubscriptionPayload(
        current.ID, owner, current.URL, "research", current.Version,
        dssmodels.CellsVolume4D{Cells: requestCells, StartTime: &start, EndTime: &end}, true)
    require.NoError(t, err)
    _, err = store.Transact(ctx, req)
    t.Logf("real_sql: update_err=%v, error_code=%v", err, stacktrace.GetCode(err))
    postCount, postErr := repo.MaxSubscriptionCountInCellsByOwner(ctx, s2.CellUnion{fullCell}, owner)
    require.NoError(t, postErr)
    t.Logf("real_sql: full_cell_count_after_update=%d", postCount)
    require.Equal(t, 11, postCount, "proof that SQL truncation actually increased the full cell to 11")
    require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err),
        "invariant violation: update entered an already-full cell")
}

