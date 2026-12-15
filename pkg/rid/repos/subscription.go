package repos

import (
	"context"
	"time"

	"github.com/golang/geo/s2"
	dssmodels "github.com/interuss/dss/pkg/models"
	ridmodels "github.com/interuss/dss/pkg/rid/models"
)

// Subscription is an interface to a storage layer for the Subscription entity
type Subscription interface {
	// Returns nil, nil if not found
	GetSubscription(ctx context.Context, id dssmodels.ID) (*ridmodels.Subscription, error)

	// DeleteSubscription deletes the IdentificationServiceArea identified by "id" and owned by "owner".
	// Returns the delete IdentificationServiceArea and all Subscriptions affected by the delete.
	// Returns nil, nil if ID, version not found
	DeleteSubscription(ctx context.Context, sub *ridmodels.Subscription) (*ridmodels.Subscription, error)

	// InsertSubscription inserts or updates an ISA.
	InsertSubscription(ctx context.Context, sub *ridmodels.Subscription) (*ridmodels.Subscription, error)

	// UpdateSubscription
	// Returns nil, nil if ID, version not found
	UpdateSubscription(ctx context.Context, sub *ridmodels.Subscription) (*ridmodels.Subscription, error)

	// SearchSubscriptions returns all subscriptions ownded by in "cells".
	SearchSubscriptions(ctx context.Context, cells s2.CellUnion) ([]*ridmodels.Subscription, error)

	// SearchSubscriptionsByOwner returns all subscriptions ownded by "owner" in "cells".
	SearchSubscriptionsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) ([]*ridmodels.Subscription, error)

	// UpdateNotificationIdxsInCells incremement the notification for each sub in the given cells.
	UpdateNotificationIdxsInCells(ctx context.Context, cells s2.CellUnion) ([]*ridmodels.Subscription, error)

	// MaxSubscriptionCountInCellsByOwner finds, out of a set of cells, the cell with the most subscriptions
	// belonging to the given owner, and returns that number.
	MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error)

	// ListExpiredSubscriptions lists the IDs of all expired Subscriptions.
	ListExpiredSubscriptions(ctx context.Context, threshold time.Time) ([]dssmodels.ID, error)

	// DeleteExpiredSubscriptions deletes up to `limit` expired Subscriptions and
	// returns the IDs of the deleted Subscriptions. A limit of 0 means unlimited.
	DeleteExpiredSubscriptions(ctx context.Context, threshold time.Time, limit int) ([]dssmodels.ID, error)

	// Count the number of existing subscriptions
	CountSubscriptions(ctx context.Context) (int64, error)
}

/*
SubscriptionUpdateCapacity is a transaction-local capability. The Raft

	operation applies against the underlying memory repository.
*/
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
