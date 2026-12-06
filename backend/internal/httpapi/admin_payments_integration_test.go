package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
	"ecommerce/backend/internal/platform"
	"ecommerce/backend/internal/portal"
)

// TestAdminVendorPayments walks PAY-29's done check: the admin's read-only
// view of a vendor's payment account, and the "needs attention" item for an
// invalid one. Requires DATABASE_URL (a migrated database).
func TestAdminVendorPayments(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	const adminKey = "admin-key"
	payments := payment.NewService(pool, payment.Registry{"fake": fake.New}, nil, 5*time.Minute, logger)
	srv := httptest.NewServer(NewRouter(Deps{
		Queries: db.New(pool), Portal: portal.NewService(pool), Platform: platform.NewService(pool),
		Payments: payments, AdminKey: adminKey, Logger: logger,
	}))
	defer srv.Close()

	call := func(path, key string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if key != "" {
			req.Header.Set("X-Admin-Key", key)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, strings.TrimSpace(string(b))
	}

	vendor, err := portal.NewService(pool).CreateVendor(ctx, "test-adminpay-"+strings.ToLower(uuid.NewString()[:8]), "Admin Pay Vendor")
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	path := "/v1/admin/vendors/" + vendor.ID.String() + "/payments"

	// No account yet: card isn't set up.
	if status, body := call(path, adminKey); status != http.StatusOK || body != "null" {
		t.Errorf("no account: got %d %s, want 200 null", status, body)
	}

	var accountID uuid.UUID
	err = pool.QueryRow(ctx, `
		INSERT INTO vendor_payment_accounts (vendor_id, provider, live, secret_key_enc,
			secret_key_last4, webhook_id, webhook_secret_enc, status)
		VALUES ($1, 'fake', false, '\x00', '5678', 'fake_webhook', '\x00', 'active')
		RETURNING id`, vendor.ID).Scan(&accountID)
	if err != nil {
		t.Fatalf("create account: %v", err)
	}

	// Same shape as the vendor endpoint: snake_case, last 4 only, no internal id.
	status, body := call(path, adminKey)
	if status != http.StatusOK {
		t.Fatalf("account: got %d %s", status, body)
	}
	var acc map[string]any
	if err := json.Unmarshal([]byte(body), &acc); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if acc["key_last4"] != "5678" || acc["status"] != "active" || acc["provider"] != "fake" {
		t.Errorf("account body = %s", body)
	}
	for _, leak := range []string{"secret_key", "webhook", accountID.String(), `"ID"`} {
		if strings.Contains(body, leak) {
			t.Errorf("account body leaks %q: %s", leak, body)
		}
	}

	if status, _ := call("/v1/admin/vendors/"+uuid.NewString()+"/payments", adminKey); status != http.StatusNotFound {
		t.Errorf("unknown vendor: got %d, want 404", status)
	}
	if status, _ := call(path, ""); status != http.StatusUnauthorized {
		t.Errorf("no admin credentials: got %d, want 401", status)
	}

	// The overview flags the vendor only while its account is invalid.
	flagged := func() (bool, string) {
		t.Helper()
		_, body := call("/v1/admin/overview", adminKey)
		var out struct {
			Attention []platform.AttentionItem `json:"attention"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("decode overview: %v", err)
		}
		for _, it := range out.Attention {
			if it.Kind == platform.KindPaymentAccountInvalid && it.VendorID == vendor.ID.String() {
				return true, it.Detail
			}
		}
		return false, ""
	}
	setStatus := func(status string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE vendor_payment_accounts SET status = $2, last_error = 'Stripe rejected the key' WHERE id = $1`,
			accountID, status); err != nil {
			t.Fatal(err)
		}
	}

	if on, _ := flagged(); on {
		t.Error("active account flagged as needing attention")
	}
	setStatus("invalid")
	if on, detail := flagged(); !on || !strings.Contains(detail, "Stripe rejected the key") {
		t.Errorf("invalid account: flagged=%v detail=%q, want flagged with last_error", on, detail)
	}
	setStatus("disabled")
	if on, _ := flagged(); on {
		t.Error("disabled account flagged as needing attention")
	}
}
