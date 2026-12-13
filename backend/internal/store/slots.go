package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

// Slot is one bookable hour for delivery or collection, in branch time.
type Slot struct {
	Date      string    // YYYY-MM-DD
	Start     time.Time // in the branch's timezone
	End       time.Time
	Available bool // false = full; only set by Slots
	// Scheduled: booked while the shop is closed, or for a later day, so the
	// shop has until the slot starts to accept it. Only set by checkSlot.
	Scheduled bool
}

// OrderSlot is the slot an order booked, as branch-local "HH:MM".
type OrderSlot struct {
	Start string
	End   string
}

const microsPerMinute = int64(time.Minute / time.Microsecond)

// dayIntervals returns the opening intervals of day (a date in the branch's
// timezone) as [open, close] minutes from midnight. An override for that
// date replaces the weekly hours, as in isOpenOn; a closed override, or no
// hours, gives nil.
func dayIntervals(day time.Time, hours []db.BranchOpeningHour, exceptions []db.BranchHoursException) [][2]int64 {
	y, m, d := day.Date()
	var out [][2]int64
	overridden := false
	for _, e := range exceptions {
		ey, em, ed := e.Date.Time.Date() // DATE arrives as midnight UTC; read it as-is
		if ey != y || em != m || ed != d {
			continue
		}
		if e.Closed {
			return nil
		}
		overridden = true
		out = append(out, [2]int64{e.OpenTime.Microseconds / microsPerMinute, e.CloseTime.Microseconds / microsPerMinute})
	}
	if overridden {
		return out
	}
	weekday := int16(day.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	for _, h := range hours {
		if h.DayOfWeek == weekday {
			out = append(out, [2]int64{h.OpenTime.Microseconds / microsPerMinute, h.CloseTime.Microseconds / microsPerMinute})
		}
	}
	return out
}

// daySlots lists the one-hour slots of day: from each interval's opening,
// hour by hour while a whole hour still fits before closing. Times are built
// with time.Date so they are wall-clock times, right across clock changes.
func daySlots(day time.Time, loc *time.Location, hours []db.BranchOpeningHour, exceptions []db.BranchHoursException) []Slot {
	y, m, d := day.Date()
	var slots []Slot
	for _, iv := range dayIntervals(day, hours, exceptions) {
		for start := iv[0]; start+60 <= iv[1]; start += 60 {
			slots = append(slots, Slot{
				Date:  day.Format(time.DateOnly),
				Start: time.Date(y, m, d, 0, int(start), 0, 0, loc),
				End:   time.Date(y, m, d, 0, int(start)+60, 0, 0, loc),
			})
		}
	}
	slices.SortFunc(slots, func(a, b Slot) int { return a.Start.Compare(b.Start) })
	return slots
}

// slotOpen: a slot takes orders until cutoffMinutes before it starts.
func slotOpen(s Slot, now time.Time, cutoffMinutes int32) bool {
	return now.Before(s.Start.Add(-time.Duration(cutoffMinutes) * time.Minute))
}

// isScheduled reports whether an order placed at now for slot is scheduled:
// it's a "now" order only if the shop is open at this moment (inside one of
// today's opening intervals, overrides included) and the slot is today.
// exceptions must include today's.
func isScheduled(now time.Time, slot Slot, hours []db.BranchOpeningHour, exceptions []db.BranchHoursException) bool {
	loc := slot.Start.Location()
	today := truncateToDate(now.In(loc))
	if slot.Date != today.Format(time.DateOnly) {
		return true
	}
	y, m, d := today.Date()
	for _, iv := range dayIntervals(today, hours, exceptions) {
		open := time.Date(y, m, d, 0, int(iv[0]), 0, 0, loc)
		closeAt := time.Date(y, m, d, 0, int(iv[1]), 0, 0, loc)
		if !now.Before(open) && now.Before(closeAt) {
			return false
		}
	}
	return true
}

// openSlots lists every slot from today through today + maxDaysAhead
// (branch time) whose cut-off hasn't passed, in time order.
func openSlots(now time.Time, loc *time.Location, hours []db.BranchOpeningHour, exceptions []db.BranchHoursException, cutoffMinutes int32) []Slot {
	today := truncateToDate(now.In(loc))
	var out []Slot
	for i := 0; i <= maxDaysAhead; i++ {
		for _, s := range daySlots(today.AddDate(0, 0, i), loc, hours, exceptions) {
			if slotOpen(s, now, cutoffMinutes) {
				out = append(out, s)
			}
		}
	}
	return out
}

// Slots lists the branch's bookable slots for the shop page, each marked
// available unless full. exceptions must cover today through today +
// maxDaysAhead. Orders are counted in one query for the whole window.
func (s *Service) Slots(ctx context.Context, info db.BranchInfo, hours []db.BranchOpeningHour, exceptions []db.BranchHoursException) ([]Slot, error) {
	loc := branchLocation(info.Timezone)
	now := s.now()
	slots := openSlots(now, loc, hours, exceptions, info.SlotCutoffMinutes)
	today := truncateToDate(now.In(loc))
	counts, err := s.queries.CountSlotOrders(ctx, db.CountSlotOrdersParams{
		BranchID: info.BranchID,
		FromDate: toPgDate(today),
		ToDate:   toPgDate(today.AddDate(0, 0, maxDaysAhead)),
	})
	if err != nil {
		return nil, err
	}
	taken := make(map[string]int32, len(counts))
	for _, c := range counts {
		taken[slotKey(c.FulfilmentDate, c.SlotStart)] = c.Orders
	}
	for i := range slots {
		slots[i].Available = taken[slotKey(toPgDate(slots[i].Start), clockOf(slots[i].Start))] < info.SlotMaxOrders
	}
	return slots, nil
}

func slotKey(date pgtype.Date, start pgtype.Time) string {
	return date.Time.Format(time.DateOnly) + " " + FormatClock(start)
}

// clockOf is t's wall-clock time of day as a Postgres TIME.
func clockOf(t time.Time) pgtype.Time {
	return pgtype.Time{Microseconds: int64(t.Hour()*60+t.Minute()) * microsPerMinute, Valid: true}
}

// FormatClock formats a Postgres TIME as "HH:MM".
func FormatClock(t pgtype.Time) string {
	minutes := t.Microseconds / microsPerMinute
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// SlotOf is an order's slot, or nil for orders from before slots.
func SlotOf(start, end pgtype.Time) *OrderSlot {
	if !start.Valid || !end.Valid {
		return nil
	}
	return &OrderSlot{Start: FormatClock(start), End: FormatClock(end)}
}

// SlotEndAt is when an order's slot ends, in the branch's timezone; zero
// when the order has no slot.
func SlotEndAt(date pgtype.Date, end pgtype.Time, loc *time.Location) time.Time {
	if !end.Valid {
		return time.Time{}
	}
	y, m, d := date.Time.Date()
	return time.Date(y, m, d, 0, int(end.Microseconds/microsPerMinute), 0, 0, loc)
}

func branchLocation(timezone string) *time.Location {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}
