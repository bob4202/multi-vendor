package store

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

func starts(slots []Slot) []string {
	out := make([]string, 0, len(slots))
	for _, s := range slots {
		out = append(out, s.Date+" "+s.Start.Format("15:04")+"-"+s.End.Format("15:04"))
	}
	return out
}

func TestDaySlots(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	wed := time.Date(2026, 10, 14, 0, 0, 0, 0, london) // a Wednesday
	pgDay := pgtype.Date{Time: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), Valid: true}
	split := []db.BranchOpeningHour{
		{DayOfWeek: 3, OpenTime: clockAt(9, 0), CloseTime: clockAt(11, 30)},
		{DayOfWeek: 3, OpenTime: clockAt(14, 0), CloseTime: clockAt(16, 0)},
	}

	cases := []struct {
		name       string
		day        time.Time
		hours      []db.BranchOpeningHour
		exceptions []db.BranchHoursException
		want       []string
	}{
		{"split hours, leftover half hour dropped", wed, split, nil,
			[]string{"2026-10-14 09:00-10:00", "2026-10-14 10:00-11:00", "2026-10-14 14:00-15:00", "2026-10-14 15:00-16:00"}},
		{"no hours that weekday", wed.AddDate(0, 0, 1), split, nil, []string{}},
		{"closed override", wed, split, []db.BranchHoursException{{Date: pgDay, Closed: true}}, []string{}},
		{"special hours replace the week", wed, split,
			[]db.BranchHoursException{{Date: pgDay, OpenTime: clockAt(12, 15), CloseTime: clockAt(14, 15)}},
			[]string{"2026-10-14 12:15-13:15", "2026-10-14 13:15-14:15"}},
		{"interval shorter than an hour", wed, []db.BranchOpeningHour{{DayOfWeek: 3, OpenTime: clockAt(9, 0), CloseTime: clockAt(9, 45)}}, nil, []string{}},
	}
	for _, c := range cases {
		got := starts(daySlots(c.day, london, c.hours, c.exceptions))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// On the day the clocks go back, slots are still wall-clock hours.
func TestDaySlotsClockChange(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	sun := time.Date(2026, 10, 25, 0, 0, 0, 0, london) // BST ends at 02:00
	hours := []db.BranchOpeningHour{{DayOfWeek: 7, OpenTime: clockAt(0, 0), CloseTime: clockAt(4, 0)}}
	got := starts(daySlots(sun, london, hours, nil))
	want := []string{"2026-10-25 00:00-01:00", "2026-10-25 01:00-02:00", "2026-10-25 02:00-03:00", "2026-10-25 03:00-04:00"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestOpenSlots(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	hours := make([]db.BranchOpeningHour, 0, 7)
	for d := int16(1); d <= 7; d++ {
		hours = append(hours, db.BranchOpeningHour{DayOfWeek: d, OpenTime: clockAt(9, 0), CloseTime: clockAt(12, 0)})
	}
	// 09:30 on Wed 14 Oct with a 60-minute cut-off: 09:00 has started and
	// 10:00 closed at 09:00, so today only 11:00 is left.
	now := time.Date(2026, 10, 14, 9, 30, 0, 0, london)
	got := openSlots(now, london, hours, nil, 60)
	if len(got) != 1+5*3 {
		t.Fatalf("got %d slots, want 16: %v", len(got), starts(got))
	}
	if first := starts(got)[0]; first != "2026-10-14 11:00-12:00" {
		t.Errorf("first slot %s, want today 11:00", first)
	}
	if last := starts(got)[len(got)-1]; last != "2026-10-19 11:00-12:00" {
		t.Errorf("last slot %s, want today+5 11:00", last)
	}
	// Exactly at the cut-off the slot is closed.
	if slotOpen(got[0], time.Date(2026, 10, 14, 10, 0, 0, 0, london), 60) {
		t.Error("11:00 slot should close at 10:00")
	}
}

func TestIsScheduled(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	// Wednesday 14 Oct 2026, split hours 09:00-13:00 and 14:00-18:00.
	hours := []db.BranchOpeningHour{
		{DayOfWeek: 3, OpenTime: clockAt(9, 0), CloseTime: clockAt(13, 0)},
		{DayOfWeek: 3, OpenTime: clockAt(14, 0), CloseTime: clockAt(18, 0)},
		{DayOfWeek: 4, OpenTime: clockAt(9, 0), CloseTime: clockAt(18, 0)},
	}
	at := func(day, h, m int) time.Time { return time.Date(2026, 10, day, h, m, 0, 0, london) }
	slotAt := func(day, h int) Slot {
		return Slot{Date: at(day, 0, 0).Format(time.DateOnly), Start: at(day, h, 0), End: at(day, h+1, 0)}
	}
	closedToday := []db.BranchHoursException{{Date: pgtype.Date{Time: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), Valid: true}, Closed: true}}

	cases := []struct {
		name       string
		now        time.Time
		slot       Slot
		exceptions []db.BranchHoursException
		want       bool
	}{
		{"open now, slot today", at(14, 10, 0), slotAt(14, 15), nil, false},
		{"opening minute counts as open", at(14, 9, 0), slotAt(14, 15), nil, false},
		{"open now, slot tomorrow", at(14, 10, 0), slotAt(15, 10), nil, true},
		{"after hours, slot today", at(14, 18, 0), slotAt(14, 17), nil, true},
		{"before opening, slot today", at(14, 8, 0), slotAt(14, 10), nil, true},
		{"between split intervals, slot today", at(14, 13, 30), slotAt(14, 15), nil, true},
		{"closed-day override, slot today", at(14, 10, 0), slotAt(14, 15), closedToday, true},
	}
	for _, c := range cases {
		if got := isScheduled(c.now, c.slot, hours, c.exceptions); got != c.want {
			t.Errorf("%s: scheduled = %v, want %v", c.name, got, c.want)
		}
	}
}
