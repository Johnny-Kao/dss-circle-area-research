package operations

import (
	"context"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"github.com/google/uuid"
	dsserr "github.com/interuss/dss/pkg/errors"
	dssmodels "github.com/interuss/dss/pkg/models"
	ridmodels "github.com/interuss/dss/pkg/rid/models"
	"github.com/interuss/dss/pkg/rid/repos"
	ridmemstore "github.com/interuss/dss/pkg/rid/store/memstore"
	"github.com/interuss/stacktrace"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newResearchMemoryRepo(t *testing.T, ctx context.Context) repos.Repository {
	t.Helper()
	store, err := ridmemstore.Init(ctx, zap.NewNop())
	require.NoError(t, err)
	repo, err := store.Interact(ctx)
	require.NoError(t, err)
	return repo
}

func TestMemoryStoreSubscriptionUpdateAtAreaLimit(t *testing.T) {
	ctx := newTestContext()
	repo := newResearchMemoryRepo(t, ctx)
	owner := dssmodels.Owner("memory-update-at-cap")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}

	var first *ridmodels.Subscription
	for i := 0; i < maxSubscriptionsPerArea; i++ {
		sub, err := insertSubscription(ctx, repo, &ridmodels.Subscription{
			ID:    dssmodels.ID(uuid.NewString()),
			Owner: owner,
			URL:   "https://example.com/old",
			CellsVolume4D: dssmodels.CellsVolume4D{
				Cells: cells, StartTime: &startTime, EndTime: &endTime,
			},
		})
		require.NoError(t, err)
		if i == 0 {
			first = sub
		}
	}
	require.NotNil(t, first)

	updated := *first
	updated.URL = "https://example.com/new"
	ret, err := updateSubscription(ctx, repo, &updated)
	require.NoError(t, err, "updating one of 10 existing subscriptions should not be rejected as an 11th")
	require.NotNil(t, ret)
	require.Equal(t, updated.URL, ret.URL)

	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, maxSubscriptionsPerArea, count)
}

func TestMemoryStoreSubscriptionMoveIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newResearchMemoryRepo(t, ctx)
	owner := dssmodels.Owner("memory-move-into-full-cell")
	fullCell := s2.CellID(12494535901059219456)
	sourceCell := s2.CellID(12494535832339742720)

	newSub := func(cell s2.CellID) *ridmodels.Subscription {
		return &ridmodels.Subscription{
			ID:    dssmodels.ID(uuid.NewString()),
			Owner: owner,
			URL:   "https://example.com/sub",
			CellsVolume4D: dssmodels.CellsVolume4D{
				Cells: s2.CellUnion{cell}, StartTime: &startTime, EndTime: &endTime,
			},
		}
	}
	for i := 0; i < maxSubscriptionsPerArea; i++ {
		_, err := insertSubscription(ctx, repo, newSub(fullCell))
		require.NoError(t, err)
	}
	source, err := insertSubscription(ctx, repo, newSub(sourceCell))
	require.NoError(t, err)

	attempt := *source
	attempt.CellsVolume4D = dssmodels.CellsVolume4D{
		Cells: s2.CellUnion{fullCell}, StartTime: &startTime, EndTime: &endTime,
	}
	_, err = updateSubscription(ctx, repo, &attempt)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, source.ID)
	require.NoError(t, err)
	require.Equal(t, s2.CellUnion{sourceCell}, stored.Cells)
}

func TestMemoryStoreSubscriptionExpandIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newResearchMemoryRepo(t, ctx)
	owner := dssmodels.Owner("memory-expand-into-full-cell")
	cellA := s2.CellID(12494535901059219456)
	cellB := s2.CellID(12494535832339742720)

	newSub := func(cell s2.CellID) *ridmodels.Subscription {
		return &ridmodels.Subscription{
			ID:    dssmodels.ID(uuid.NewString()),
			Owner: owner,
			URL:   "https://example.com/sub",
			CellsVolume4D: dssmodels.CellsVolume4D{
				Cells: s2.CellUnion{cell}, StartTime: &startTime, EndTime: &endTime,
			},
		}
	}

	var candidate *ridmodels.Subscription
	for i := 0; i < maxSubscriptionsPerArea; i++ {
		sub, err := insertSubscription(ctx, repo, newSub(cellA))
		require.NoError(t, err)
		if i == 0 {
			candidate = sub
		}
		_, err = insertSubscription(ctx, repo, newSub(cellB))
		require.NoError(t, err)
	}
	require.NotNil(t, candidate)

	attempt := *candidate
	attempt.CellsVolume4D = dssmodels.CellsVolume4D{
		Cells: s2.CellUnion{cellA, cellB}, StartTime: &startTime, EndTime: &endTime,
	}
	_, err := updateSubscription(ctx, repo, &attempt)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, candidate.ID)
	require.NoError(t, err)
	require.Equal(t, s2.CellUnion{cellA}, stored.Cells)
}

func TestMemoryStoreExpiredSubscriptionRenewalIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newResearchMemoryRepo(t, ctx)
	owner := dssmodels.Owner("memory-expired-renewal-at-cap")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}
	now := fakeClock.Now()
	expiredStart := now.Add(-2 * time.Hour)
	expiredEnd := now.Add(-time.Hour)

	expired, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
		ID:    dssmodels.ID(uuid.NewString()),
		Owner: owner,
		URL:   "https://example.com/expired",
		Writer: "test-locality",
		CellsVolume4D: dssmodels.CellsVolume4D{
			Cells: cells, StartTime: &expiredStart, EndTime: &expiredEnd,
		},
	})
	require.NoError(t, err)
	require.NotNil(t, expired)

	for i := 0; i < maxSubscriptionsPerArea; i++ {
		_, err := insertSubscription(ctx, repo, &ridmodels.Subscription{
			ID:    dssmodels.ID(uuid.NewString()),
			Owner: owner,
			URL:   "https://example.com/live",
			CellsVolume4D: dssmodels.CellsVolume4D{
				Cells: cells, StartTime: &startTime, EndTime: &endTime,
			},
		})
		require.NoError(t, err)
	}

	newStart := now
	newEnd := now.Add(time.Hour)
	request, err := NewUpdateSubscriptionPayload(
		expired.ID, owner, "https://example.com/renewed", "test-locality", expired.Version,
		dssmodels.CellsVolume4D{Cells: cells, StartTime: &newStart, EndTime: &newEnd}, true,
	)
	require.NoError(t, err)

	_, err = executeUpdateSubscription(ctx, repo, request)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, expired.ID)
	require.NoError(t, err)
	require.Equal(t, expired.URL, stored.URL)
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, maxSubscriptionsPerArea, count)
}

func TestMemoryStoreExpiredToExpiredUpdateAtFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newResearchMemoryRepo(t, ctx)
	owner := dssmodels.Owner("memory-expired-to-expired-at-cap")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}
	now := fakeClock.Now()
	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)

	old, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
		ID:    dssmodels.ID(uuid.NewString()),
		Owner: owner,
		URL:   "https://example.com/expired",
		Writer: "test-locality",
		CellsVolume4D: dssmodels.CellsVolume4D{
			Cells: cells, StartTime: &oldStart, EndTime: &oldEnd,
		},
	})
	require.NoError(t, err)
	require.NotNil(t, old)

	for i := 0; i < maxSubscriptionsPerArea; i++ {
		_, err := insertSubscription(ctx, repo, &ridmodels.Subscription{
			ID:    dssmodels.ID(uuid.NewString()),
			Owner: owner,
			URL:   "https://example.com/live",
			CellsVolume4D: dssmodels.CellsVolume4D{
				Cells: cells, StartTime: &startTime, EndTime: &endTime,
			},
		})
		require.NoError(t, err)
	}

	newStart := now.Add(-2 * time.Minute)
	newEnd := now.Add(-time.Minute)
	request, err := NewUpdateSubscriptionPayload(
		old.ID, owner, "https://example.com/still-expired", "test-locality", old.Version,
		dssmodels.CellsVolume4D{Cells: cells, StartTime: &newStart, EndTime: &newEnd}, true,
	)
	require.NoError(t, err)

	_, err = executeUpdateSubscription(ctx, repo, request)
	require.NoError(t, err, "an update that remains expired must not consume a live subscription slot")
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, maxSubscriptionsPerArea, count)
}
