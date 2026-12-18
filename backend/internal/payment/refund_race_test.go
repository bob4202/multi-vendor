package payment_test

// PAY-27: a refund is counted once, whichever of the refund job and the
// provider's refund webhook lands first. Requires DATABASE_URL (a migrated
// database).
//
// How the race is staged: the registry's "fake" provider is wrapped so that
// right after Refund succeeds at the provider (and before the job opens its
// transaction), a test hook can deliver the refund webhook. That's exactly
// the gap the bug lives in.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

const webhookSecret = "whsec_test"

// hookedProvider is the fake provider, plus a hook that runs after a
// successful Refund: the moment Stripe has refunded but our row isn't
// updated yet.
type hookedProvider struct {
	payment.Provider
	afterRefund func(refundRef string, amount int64)
}

func (h hookedProvider) Refund(ctx context.Context, ref string, amount int64, idemKey string) (string, error) {
	refundRef, err := h.Provider.Refund(ctx, ref, amount, idemKey)
	if err == nil && h.afterRefund != nil {
		h.afterRefund(refundRef, amount)
	}
	return refundRef, err
}

// refundEnv is one captured payment, ready to be refunded.
type refundEnv struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	q         *db.Queries
	svc       *payment.Service
	accountID uuid.UUID
	paymentID uuid.UUID
	events    int
	creds     payment.Credentials // what the provider was last built with
	// Set by a test to run between the provider's refund and the job's
	// transaction. nil = no webhook in the gap.
	afterRefund func(refundRef string, amount int64)
}

// newRefundEnv seeds a vendor, branch, completed order, active fake
// account and a payment with `captured` pence captured.
func newRefundEnv(t *testing.T, captured int64) *refundEnv {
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
	fake.Reset()

	e := &refundEnv{t: t, ctx: ctx, pool: pool, q: db.New(pool)}
	box := testSecretBox(t)
	registry := payment.Registry{
		"fake": func(c payment.Credentials) (payment.Provider, error) {
			e.creds = c
			p, err := fake.New(c)
			if err != nil {
				return nil, err
			}
			// Read e.afterRefund at call time, so a test can set it later.
			return hookedProvider{Provider: p, afterRefund: func(ref string, amount int64) {
				if e.afterRefund != nil {
					e.afterRefund(ref, amount)
				}
			}}, nil
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.svc = payment.NewService(pool, registry, box, 0, logger)

	suffix := strings.ToLower(uuid.NewString()[:8])
	vendor, err := e.q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-refund-" + suffix, Name: "Refund Test"})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	var branchID, orderID uuid.UUID
	err = pool.QueryRow(ctx, `
		INSERT INTO branches (name, host, api_username, api_key_cipher, vendor_id)
		VALUES ('Refund Test', $1, 'test', '\x00', $2) RETURNING id`,
		"refund-"+suffix+".test", vendor.ID).Scan(&branchID)
	if err != nil {
		t.Fatalf("create branch: %v", err)
	}
	err = pool.QueryRow(ctx, `
		INSERT INTO orders (branch_id, reference, status, fulfilment_type, fulfilment_date,
			customer_name, customer_email, customer_phone, subtotal, delivery_fee, total,
			idempotency_key, request_hash)
		VALUES ($1, $2, 'completed', 'collection', current_date,
			'Test', 'test@example.com', '07700900000', $3, 0, $3, $2, '\x00')
		RETURNING id`, branchID, "R-"+suffix, captured).Scan(&orderID)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	keyEnc, err := box.Encrypt("fake_sk_test_12345678")
	if err != nil {
		t.Fatal(err)
	}
	whEnc, err := box.Encrypt(webhookSecret)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `
		INSERT INTO vendor_payment_accounts (vendor_id, provider, live, secret_key_enc,
			secret_key_last4, webhook_id, webhook_secret_enc, status)
		VALUES ($1, 'fake', false, $2, '5678', 'fake_webhook', $3, 'active')
		RETURNING id`, vendor.ID, keyEnc, whEnc).Scan(&e.accountID)
	if err != nil {
		t.Fatalf("create account: %v", err)
	}

	err = pool.QueryRow(ctx, `
		INSERT INTO payments (order_id, branch_id, provider, payment_account_id, expires_at,
			status, amount_authorised, amount_captured, captured_at)
		VALUES ($1, $2, 'fake', $3, now(), 'captured', $4, $4, now())
		RETURNING id`, orderID, branchID, e.accountID, captured).Scan(&e.paymentID)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}

	// The provider's side: a held and captured charge to refund from.
	p, _ := fake.New(payment.Credentials{})
	s, err := p.CreateSession(ctx, payment.SessionInput{PaymentID: e.paymentID, Amount: captured})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Capture(ctx, s.ProviderRef, captured, "cap-"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE payments SET provider_ref = $1, payment_ref = $1 WHERE id = $2`,
		s.ProviderRef, e.paymentID); err != nil {
		t.Fatal(err)
	}
	// A job left queued (a failing run) would be picked up later by a
	// running API's worker, which has none of this test's provider memory.
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`UPDATE payment_jobs SET status = 'cancelled' WHERE payment_id = $1 AND status = 'queued'`, e.paymentID)
	})
	return e
}

// queueRefund adds a refund job, as the portal's Refund button would.
func (e *refundEnv) queueRefund(amount int64) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO payment_jobs (payment_id, kind, amount) VALUES ($1, 'refund', $2)
		RETURNING id`, e.paymentID, amount).Scan(&id)
	if err != nil {
		e.t.Fatalf("queue refund: %v", err)
	}
	return id
}

// runJobs runs one worker round: every due job in one batch.
func (e *refundEnv) runJobs() {
	e.t.Helper()
	if err := e.svc.ClaimJobs(e.ctx); err != nil {
		e.t.Fatalf("claim jobs: %v", err)
	}
}

// refundWebhook delivers the provider's "refunded" webhook for one refund:
// its id, its own amount, and the running total refunded on the charge
// (what Stripe's charge.refunded carries today). Each call is a new event
// id, as a provider resending about the same refund would be.
func (e *refundEnv) refundWebhook(refundRef string, refundAmount, total int64) {
	e.t.Helper()
	e.events++
	body := fmt.Sprintf(`{"id":"evt_%s_%d","kind":"refunded","payment_id":%q,"amount":%d,"refund_ref":%q,"refund_amount":%d}`,
		e.paymentID, e.events, e.paymentID, total, refundRef, refundAmount)
	req := httptest.NewRequest("POST", "/v1/webhooks/fake/"+e.accountID.String(), strings.NewReader(body))
	req.Header.Set("X-Fake-Secret", webhookSecret)
	if err := e.svc.HandleWebhook(e.ctx, "fake", e.accountID, req, []byte(body)); err != nil {
		e.t.Fatalf("webhook: %v", err)
	}
}

// want checks the payment's refunded total and status.
func (e *refundEnv) want(refunded int64, status string) {
	e.t.Helper()
	var gotRefunded int64
	var gotStatus string
	err := e.pool.QueryRow(e.ctx, `SELECT amount_refunded, status FROM payments WHERE id = $1`,
		e.paymentID).Scan(&gotRefunded, &gotStatus)
	if err != nil {
		e.t.Fatal(err)
	}
	if gotRefunded != refunded || gotStatus != status {
		e.t.Errorf("payment = %d %s, want %d %s", gotRefunded, gotStatus, refunded, status)
	}
}

// wantJobDone checks the job finished (not left queued to retry or failed).
func (e *refundEnv) wantJobDone(jobID uuid.UUID) {
	e.t.Helper()
	var status string
	var lastErr *string
	err := e.pool.QueryRow(e.ctx, `SELECT status, last_error FROM payment_jobs WHERE id = $1`,
		jobID).Scan(&status, &lastErr)
	if err != nil {
		e.t.Fatal(err)
	}
	if status != "done" {
		msg := ""
		if lastErr != nil {
			msg = *lastErr
		}
		e.t.Errorf("job status = %s (last error %q), want done", status, msg)
	}
}

// The bug: the webhook lands after the provider refunded but before the
// job's transaction. Today the job adds its £5 on top of the webhook's £5.
func TestRefundWebhookBetweenProviderAndJob(t *testing.T) {
	e := newRefundEnv(t, 2210)
	job := e.queueRefund(500)
	e.afterRefund = func(ref string, amount int64) { e.refundWebhook(ref, amount, 500) }

	e.runJobs()

	e.want(500, "partially_refunded")
	e.wantJobDone(job)
}

// The job finishes first, then the webhook confirms the same refund.
func TestRefundJobThenWebhook(t *testing.T) {
	e := newRefundEnv(t, 2210)
	var refundRef string
	e.afterRefund = func(ref string, _ int64) { refundRef = ref }
	job := e.queueRefund(500)

	e.runJobs()
	e.want(500, "partially_refunded")

	e.refundWebhook(refundRef, 500, 500)
	e.want(500, "partially_refunded")
	e.wantJobDone(job)
}

// The provider sends about the same refund twice, with new event ids (so
// the payment_events dedupe doesn't catch it).
func TestRefundWebhookResent(t *testing.T) {
	e := newRefundEnv(t, 2210)
	e.afterRefund = func(ref string, amount int64) {
		e.refundWebhook(ref, amount, 500)
		e.refundWebhook(ref, amount, 500)
	}
	job := e.queueRefund(500)

	e.runJobs()
	e.refundWebhook("fake_refund_"+job.String(), 500, 500)

	e.want(500, "partially_refunded")
	e.wantJobDone(job)
}

// Refunding everything with the webhook in the gap. Today the job's total
// (2210 + 2210) is over the captured amount, the query matches no row, and
// the job is left to retry.
func TestFullRefundWebhookBetween(t *testing.T) {
	e := newRefundEnv(t, 2210)
	job := e.queueRefund(2210)
	e.afterRefund = func(ref string, amount int64) { e.refundWebhook(ref, amount, 2210) }

	e.runJobs()

	e.want(2210, "refunded")
	e.wantJobDone(job)
}

// PAY-17's rule: £5 then £3 in one batch add up to £8. The fake provider
// sends no refund webhooks, so this is the local-run path.
func TestTwoRefundsOneBatchNoWebhooks(t *testing.T) {
	e := newRefundEnv(t, 2210)
	a := e.queueRefund(500)
	b := e.queueRefund(300)

	e.runJobs()

	e.want(800, "partially_refunded")
	e.wantJobDone(a)
	e.wantJobDone(b)
}

// Two refunds in one batch, each one's webhook landing in its gap.
func TestTwoRefundsWebhooksBetween(t *testing.T) {
	e := newRefundEnv(t, 2210)
	var total int64
	e.afterRefund = func(ref string, amount int64) {
		total += amount // the provider's running total
		e.refundWebhook(ref, amount, total)
	}
	a := e.queueRefund(500)
	b := e.queueRefund(300)

	e.runJobs()

	e.want(800, "partially_refunded")
	e.wantJobDone(a)
	e.wantJobDone(b)
}

// Two refunds whose webhooks arrive late and out of order: the second
// refund's (total 800) before the first's (total 500).
func TestTwoRefundsWebhooksLateOutOfOrder(t *testing.T) {
	e := newRefundEnv(t, 2210)
	refs := map[int64]string{}
	e.afterRefund = func(ref string, amount int64) { refs[amount] = ref }
	a := e.queueRefund(500)
	b := e.queueRefund(300)

	e.runJobs()
	e.refundWebhook(refs[300], 300, 800)
	e.refundWebhook(refs[500], 500, 500)

	e.want(800, "partially_refunded")
	e.wantJobDone(a)
	e.wantJobDone(b)
}

// A refund made in the provider's dashboard: no job, only the webhook.
// It must still be counted.
func TestRefundFromDashboardWebhookOnly(t *testing.T) {
	e := newRefundEnv(t, 2210)

	e.refundWebhook("re_dashboard_"+e.paymentID.String(), 700, 700)

	e.want(700, "partially_refunded")
}

// A dashboard refund as Stripe sends it: no payment_id of ours, only the
// payment ref. The payment is found by its ref, scoped to the account.
func TestRefundFromDashboardFoundByPaymentRef(t *testing.T) {
	e := newRefundEnv(t, 2210)
	var paymentRef string
	if err := e.pool.QueryRow(e.ctx, `SELECT payment_ref FROM payments WHERE id = $1`, e.paymentID).Scan(&paymentRef); err != nil {
		t.Fatal(err)
	}

	e.events++
	body := fmt.Sprintf(`{"id":"evt_%s_%d","kind":"refunded","payment_ref":%q,"refund_ref":"re_dash_%s","refund_amount":300}`,
		e.paymentID, e.events, paymentRef, e.paymentID)
	req := httptest.NewRequest("POST", "/v1/webhooks/fake/"+e.accountID.String(), strings.NewReader(body))
	req.Header.Set("X-Fake-Secret", webhookSecret)
	if err := e.svc.HandleWebhook(e.ctx, "fake", e.accountID, req, []byte(body)); err != nil {
		t.Fatalf("webhook: %v", err)
	}

	e.want(300, "partially_refunded")
}
