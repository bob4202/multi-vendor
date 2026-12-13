package store

// Slot capacity against a real database. Requires DATABASE_URL (a migrated
// database); skipped otherwise.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
)

// newSlotBranch seeds a branch open 09:00-17:00 every day, taking one order
// per slot with no cut-off, an active payment account and one product.
func newSlotBranch(t *testing.T) (*Service, uuid.UUID, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)

	suffix := strings.ToLower(uuid.NewString()[:8])
	vendor, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-slots-" + suffix, Name: "Slots Test"})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	var branchID, productID uuid.UUID
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO branches (name, host, api_username, api_key_cipher, vendor_id)
		VALUES ('Slots Test', $1, 'test', '\x00', $2) RETURNING id`,
		"slots-"+suffix+".test", vendor.ID).Scan(&branchID); err != nil {
		t.Fatalf("create branch: %v", err)
	}
	mustExec(`INSERT INTO branch_info (branch_id, phone, collection, delivery, slot_cutoff_minutes, slot_max_orders)
		VALUES ($1, '020 7946 0000', true, false, 0, 1)`, branchID)
	mustExec(`INSERT INTO branch_opening_hours (branch_id, day_of_week, open_time, close_time)
		SELECT $1, d, '09:00', '17:00' FROM generate_series(1, 7) d`, branchID)
	mustExec(`INSERT INTO vendor_payment_accounts (vendor_id, provider, live, secret_key_enc, secret_key_last4, webhook_secret_enc, status)
		VALUES ($1, 'fake', false, '\x00', '0000', '\x00', 'active')`, vendor.ID)
	if err := pool.QueryRow(ctx, `INSERT INTO products (plu, name) VALUES ($1, 'Bread') RETURNING id`,
		"SLOT"+suffix).Scan(&productID); err != nil {
		t.Fatalf("create product: %v", err)
	}
	mustExec(`INSERT INTO branch_products (branch_id, product_id, external_id, price1, can_be_sold, raw)
		VALUES ($1, $2, $3, 250, true, '{}')`, branchID, productID, "ext-"+suffix)

	svc := NewService(pool, Timeouts{Accept: 5 * time.Minute, Payment: 15 * time.Minute},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return svc, branchID, productID
}

func slotOrder(branchID, productID uuid.UUID, key, date, slot string) PlaceOrderInput {
	return PlaceOrderInput{
		BranchID: branchID, IdempotencyKey: key,
		Items:           []ItemInput{{ProductID: productID, Quantity: 1}},
		FulfillmentType: "collection", FulfillmentDate: date, FulfillmentSlot: slot,
		CustomerName: "Amina Khan", CustomerEmail: "amina@example.com", CustomerPhone: "07700 900123",
		TermsVersion: "test",
	}
}

func problemCodes(err error) []string {
	var v *ValidationError
	if !errors.As(err, &v) {
		return nil
	}
	codes := []string{}
	for _, p := range v.Problems {
		codes = append(codes, p.Field+":"+p.Code)
	}
	return codes
}

// Two checkouts racing for a slot's only place: exactly one wins, the other
// is told the slot is full.
func TestPlaceOrderSlotRace(t *testing.T) {
	svc, branchID, productID := newSlotBranch(t)
	ctx := context.Background()
	// Tomorrow in branch time, so its 10:00 slot is always open.
	date := time.Now().In(mustLondon(t)).AddDate(0, 0, 1).Format(time.DateOnly)

	const racers = 8
	var wg sync.WaitGroup
	errs := make([]error, racers)
	orders := make([]Order, racers)
	for i := range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			orders[i], _, errs[i] = svc.PlaceOrder(ctx, slotOrder(branchID, productID, fmt.Sprintf("race-%d", i), date, "10:00"))
		}()
	}
	wg.Wait()

	won := 0
	for i, err := range errs {
		switch codes := problemCodes(err); {
		case err == nil:
			won++
			// Booked for tomorrow: the shop has until 10:00 to accept it.
			if !orders[i].Scheduled {
				t.Errorf("racer %d: an order for tomorrow should be scheduled", i)
			}
		case len(codes) == 1 && codes[0] == "fulfillment_slot:slot_full":
		default:
			t.Errorf("racer %d: unexpected error %v (%v)", i, err, codes)
		}
	}
	if won != 1 {
		t.Fatalf("%d checkouts took the last place, want exactly 1", won)
	}

	// The shop page shows that slot as full and the next one as free.
	info, err := svc.queries.GetBranchInfo(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	hours, err := svc.queries.ListBranchOpeningHours(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	slots, err := svc.Slots(ctx, info, hours, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, s := range slots {
		if s.Date == date {
			seen[s.Start.Format("15:04")] = s.Available
		}
	}
	if avail, ok := seen["10:00"]; !ok || avail {
		t.Errorf("10:00 tomorrow: listed=%v available=%v, want listed and full", ok, avail)
	}
	if !seen["11:00"] {
		t.Error("11:00 tomorrow should be available")
	}
}

func TestPlaceOrderSlotChecks(t *testing.T) {
	svc, branchID, productID := newSlotBranch(t)
	ctx := context.Background()
	london := mustLondon(t)
	tomorrow := time.Now().In(london).AddDate(0, 0, 1).Format(time.DateOnly)
	yesterday := time.Now().In(london).AddDate(0, 0, -1).Format(time.DateOnly)
	tooFar := time.Now().In(london).AddDate(0, 0, maxDaysAhead+1).Format(time.DateOnly)

	cases := []struct {
		name, date, slot, want string
	}{
		{"not a slot start", tomorrow, "10:30", "fulfillment_slot:invalid_slot"},
		{"after the last whole hour", tomorrow, "17:00", "fulfillment_slot:invalid_slot"},
		{"day in the past", yesterday, "10:00", "fulfillment_date:invalid_date"},
		{"beyond the window", tooFar, "10:00", "fulfillment_date:invalid_date"},
	}
	for _, c := range cases {
		_, _, err := svc.PlaceOrder(ctx, slotOrder(branchID, productID, "check-"+c.name, c.date, c.slot))
		if codes := problemCodes(err); len(codes) != 1 || codes[0] != c.want {
			t.Errorf("%s: got %v (%v), want %s", c.name, codes, err, c.want)
		}
	}

	// A slot whose cut-off has passed: with the clock at 09:00 on that day,
	// its 09:00 slot is closed.
	svc.now = func() time.Time {
		y, m, d := time.Now().In(london).AddDate(0, 0, 1).Date()
		return time.Date(y, m, d, 9, 0, 0, 0, london)
	}
	_, _, err := svc.PlaceOrder(ctx, slotOrder(branchID, productID, "check-closed", tomorrow, "09:00"))
	if codes := problemCodes(err); len(codes) != 1 || codes[0] != "fulfillment_slot:slot_closed" {
		t.Errorf("closed slot: got %v (%v)", codes, err)
	}
}

func mustLondon(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
