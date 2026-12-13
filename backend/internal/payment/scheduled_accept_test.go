package payment_test

// MV-12: a scheduled order's accept deadline is its slot's start, not a few
// minutes after payment. Requires DATABASE_URL.

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// awaitingOrder adds an order awaiting payment, with a created payment, for
// the env's branch. scheduledFor nil = a "now" order.
func (e *refundEnv) awaitingOrder(key string, scheduledFor *time.Time) (orderID, paymentID uuid.UUID) {
	e.t.Helper()
	var branchID uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT branch_id FROM payments WHERE id = $1`, e.paymentID).Scan(&branchID); err != nil {
		e.t.Fatal(err)
	}
	ref := key + "-" + uuid.NewString()[:8]
	if err := e.pool.QueryRow(e.ctx, `
		INSERT INTO orders (branch_id, reference, status, fulfilment_type, fulfilment_date,
			customer_name, customer_email, customer_phone, subtotal, delivery_fee, total,
			idempotency_key, request_hash, slot_start, slot_end, scheduled_for, payment_deadline)
		VALUES ($1, $2, 'awaiting_payment', 'collection', current_date + 1,
			'Test', 'test@example.com', '07700900000', 1000, 0, 1000, $2, '\x00', '10:00', '11:00', $3, now() + interval '15 minutes')
		RETURNING id`, branchID, ref, scheduledFor).Scan(&orderID); err != nil {
		e.t.Fatalf("create order: %v", err)
	}
	if err := e.pool.QueryRow(e.ctx, `
		INSERT INTO payments (order_id, branch_id, provider, payment_account_id, expires_at, amount_authorised)
		VALUES ($1, $2, 'fake', $3, now() + interval '30 minutes', 1000)
		RETURNING id`, orderID, branchID, e.accountID).Scan(&paymentID); err != nil {
		e.t.Fatalf("create payment: %v", err)
	}
	return orderID, paymentID
}

func TestScheduledOrderAcceptDeadlineIsSlotStart(t *testing.T) {
	e := newRefundEnv(t, 1000) // its service accepts "now" orders within 0 minutes
	slotStart := time.Now().Add(14 * time.Hour).Truncate(time.Second)

	scheduled, scheduledPay := e.awaitingOrder("sched", &slotStart)
	now, nowPay := e.awaitingOrder("now", nil)
	for _, pid := range []uuid.UUID{scheduledPay, nowPay} {
		e.sendTo(e.accountID, fmt.Sprintf(`{"id":"evt_auth_%s","kind":"authorised","payment_id":%q,"amount":1000}`, pid, pid))
	}

	var deadline time.Time
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT accept_deadline, status FROM orders WHERE id = $1`, scheduled).Scan(&deadline, &status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || !deadline.Equal(slotStart) {
		t.Fatalf("scheduled order: status %s, accept_deadline %v; want pending, %v", status, deadline, slotStart)
	}

	// ExpireOverdueOrders' condition as it would run 10 minutes from now:
	// the "now" order is overdue, the scheduled one isn't. (The query itself
	// isn't run: it would also cancel other tests' orders on the shared DB.)
	rows, err := e.pool.Query(e.ctx, `
		SELECT id FROM orders
		WHERE status = 'pending' AND accept_deadline <= now() + interval '10 minutes'
		  AND id = ANY ($1)`, []uuid.UUID{scheduled, now})
	if err != nil {
		t.Fatal(err)
	}
	var overdue []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		overdue = append(overdue, id)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	if len(overdue) != 1 || overdue[0] != now {
		t.Fatalf("overdue at +10 min = %v, want only the now order %v", overdue, now)
	}
}
