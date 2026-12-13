package store

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func clockAt(h, m int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(h*60+m) * 60_000_000, Valid: true}
}

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"07700 900123":       "+447700900123",
		"07700-900-123":      "+447700900123",
		"+44 7700 900123":    "+447700900123",
		"+44 (0)7700 900123": "+447700900123",
		"0044 7700 900123":   "+447700900123",
		"447700900123":       "+447700900123",
		"020 7946 0018":      "+442079460018",
		"+33 6 12 34 56 78":  "+33612345678",
	}
	for in, want := range cases {
		got, ok := NormalizePhone(in)
		if !ok || got != want {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "12345", "0770090012", "07700 900123 ext 4", "+44 7700 9001234", "phone"} {
		if got, ok := NormalizePhone(bad); ok {
			t.Errorf("NormalizePhone(%q) = %q, want rejected", bad, got)
		}
	}
}

func TestCollectBy(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	at := func(h, m int) time.Time { return time.Date(2026, 10, 14, h, m, 0, 0, london) }
	closes := at(18, 0)
	var none time.Time

	if got := CollectBy(at(12, 0), time.Hour, closes, none); !got.Equal(at(13, 0)) {
		t.Errorf("ready at noon: collect by %v, want 13:00", got)
	}
	if got := CollectBy(at(17, 30), time.Hour, closes, none); !got.Equal(at(18, 0)) {
		t.Errorf("ready 17:30: collect by %v, want closing 18:00", got)
	}
	if got := CollectBy(at(18, 30), time.Hour, closes, none); !got.Equal(at(19, 30)) {
		t.Errorf("ready after closing: collect by %v, want the full hour", got)
	}
	if got := CollectBy(at(12, 0), time.Hour, none, none); !got.Equal(at(13, 0)) {
		t.Errorf("no hours known: collect by %v, want 13:00", got)
	}
	// Ready at 09:00 for a 15:00-16:00 slot: not due before the slot ends.
	if got := CollectBy(at(9, 0), time.Hour, closes, at(16, 0)); !got.Equal(at(16, 0)) {
		t.Errorf("ready before its slot: collect by %v, want slot end 16:00", got)
	}
	// A slot that ended long ago doesn't shorten the window.
	if got := CollectBy(at(12, 0), time.Hour, closes, at(11, 0)); !got.Equal(at(13, 0)) {
		t.Errorf("ready after its slot: collect by %v, want 13:00", got)
	}
}
