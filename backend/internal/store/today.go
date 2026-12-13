package store

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"

	"ecommerce/backend/internal/db"
)

// CollectByFor works out collect_by for a collection order made ready at
// readyAt: the shop's closing time today and the order's slot come from the
// database, the rule itself is CollectBy.
func CollectByFor(ctx context.Context, q *db.Queries, order db.Order, readyAt time.Time, window time.Duration) (time.Time, error) {
	var closesAt time.Time
	loc := time.UTC
	info, err := q.GetBranchInfo(ctx, order.BranchID)
	switch {
	case errors.Is(err, pgx.ErrNoRows): // no store details: no closing time
	case err != nil:
		return time.Time{}, err
	default:
		loc = branchLocation(info.Timezone)
		hours, err := q.ListBranchOpeningHours(ctx, order.BranchID)
		if err != nil {
			return time.Time{}, err
		}
		today := truncateToDate(readyAt.In(loc))
		exceptions, err := q.ListBranchHoursExceptions(ctx, db.ListBranchHoursExceptionsParams{
			BranchID: order.BranchID, FromDate: toPgDate(today), ToDate: toPgDate(today),
		})
		if err != nil {
			return time.Time{}, err
		}
		y, m, d := today.Date()
		for _, iv := range dayIntervals(today, hours, exceptions) {
			if c := time.Date(y, m, d, 0, int(iv[1]), 0, 0, loc); c.After(closesAt) {
				closesAt = c
			}
		}
	}
	return CollectBy(readyAt, window, closesAt, SlotEndAt(order.FulfilmentDate, order.SlotEnd, loc)), nil
}

// CollectBy is when a collection order that's ready now must be picked up:
// window after it's ready, but no later than closing time (zero = unknown) -
// unless it was only made ready after closing, when the full window applies.
// Never before its slot ends (zero = no slot), so an order made ready early
// isn't a no-show while its slot is still running.
func CollectBy(readyAt time.Time, window time.Duration, closesAt, slotEnd time.Time) time.Time {
	by := readyAt.Add(window)
	if closesAt.After(readyAt) && closesAt.Before(by) {
		by = closesAt
	}
	if slotEnd.After(by) {
		by = slotEnd
	}
	return by
}

// NewCollectionCode is a random 6-digit code for the customer to show at
// the counter.
func NewCollectionCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
