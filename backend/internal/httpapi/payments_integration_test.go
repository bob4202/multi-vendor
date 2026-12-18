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

// TestVendorPaymentAccount walks PAY-26's done check through the real
// router with the fake provider: connect, view, reconnect, a rejected key,
// disconnect, and who may do what. Requires DATABASE_URL (a migrated
// database).
func TestVendorPaymentAccount(t *testing.T) {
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

	q := db.New(pool)
	svc := portal.NewService(pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	suffix := strings.ToLower(uuid.NewString()[:8])
	const password = "integration-test-pw"

	payments := payment.NewService(pool, payment.Registry{"fake": fake.New}, 5*time.Minute, logger).
		WithOnboarding(fake.Onboarder{}, "")

	vendor, err := svc.CreateVendor(ctx, "test-pay-"+suffix, "Pay Vendor")
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	branch, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "p1", Host: "p1-" + suffix, ApiUsername: "u", ApiKeyCipher: []byte("x"),
		IsActive: true, AllowedSecondaryDepartmentUuids: []string{}, AllowedProductRefs: []string{}, VendorID: vendor.ID, InventoryProvider: "fake",
	})
	if err != nil {
		t.Fatalf("create branch: %v", err)
	}
	newUser := func(role portal.Role) string {
		email := string(role) + "-" + suffix + "@pay.example"
		if _, _, err := svc.CreateUser(ctx, portal.CreateUserInput{
			VendorID: vendor.ID, Email: email, Name: string(role), Role: role,
			Password: password, BranchIDs: []uuid.UUID{branch.ID},
		}); err != nil {
			t.Fatalf("create %s: %v", role, err)
		}
		return email
	}
	ownerEmail, managerEmail := newUser(portal.RoleOwner), newUser(portal.RoleManager)

	srv := httptest.NewServer(NewRouter(Deps{
		Queries: q, Portal: svc, Platform: platform.NewService(pool), Payments: payments,
		AdminKey: "admin-key", Logger: logger,
	}))
	defer srv.Close()

	call := func(method, path, token, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	login := func(email string) string {
		t.Helper()
		status, body := call("POST", "/v1/vendor/auth/login", "", `{"email":"`+email+`","password":"`+password+`"}`)
		if status != http.StatusOK {
			t.Fatalf("login %s: %d %s", email, status, body)
		}
		var out struct{ Token string }
		_ = json.Unmarshal([]byte(body), &out)
		return out.Token
	}
	owner, manager := login(ownerEmail), login(managerEmail)
	connect := func(token string) (int, string) {
		return call("POST", "/v1/vendor/payments/stripe/onboarding", token, "")
	}
	checkoutOn := func() bool {
		t.Helper()
		on, err := payments.CheckoutEnabled(ctx, branch.ID)
		if err != nil {
			t.Fatalf("CheckoutEnabled: %v", err)
		}
		return on
	}

	// Nothing connected yet.
	if status, body := call("GET", "/v1/vendor/payments", owner, ""); status != http.StatusOK || strings.TrimSpace(body) != "null" {
		t.Fatalf("GET before connect: %d %s, want 200 null", status, body)
	}

	// Connect: the fake signs the shop up at once and sends the owner
	// straight back to the portal.
	status, body := connect(owner)
	if status != http.StatusOK || !strings.Contains(body, `"url":"/vendor/payments/stripe/return"`) {
		t.Fatalf("connect: %d %s", status, body)
	}
	if status, body := call("GET", "/v1/vendor/payments", manager, ""); status != http.StatusOK ||
		!strings.Contains(body, `"status":"active"`) || !strings.Contains(body, `"provider":"fake"`) {
		t.Fatalf("manager GET: %d %s", status, body)
	}
	if strings.Contains(body, "acct_") {
		t.Fatalf("the shop account id leaked: %s", body)
	}
	if !checkoutOn() {
		t.Fatal("card is off after connecting")
	}
	if status, _ := connect(owner); status != http.StatusConflict {
		t.Errorf("connect again: %d, want 409", status)
	}

	// Pasting a key is gone.
	if status, _ := call("PUT", "/v1/vendor/payments", owner, `{"provider":"fake","secret_key":"fake_sk_test_12345678"}`); status != http.StatusMethodNotAllowed {
		t.Errorf("PUT a key: %d, want 405", status)
	}

	// A manager may look but not change.
	if status, _ := connect(manager); status != http.StatusForbidden {
		t.Errorf("manager connect: %d, want 403", status)
	}
	if status, _ := call("DELETE", "/v1/vendor/payments", manager, ""); status != http.StatusForbidden {
		t.Errorf("manager DELETE: %d, want 403", status)
	}

	// Disconnect: card turns off, and GET shows nothing.
	if status, body := call("DELETE", "/v1/vendor/payments", owner, ""); status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", status, body)
	}
	if checkoutOn() {
		t.Fatal("card is still on after disconnecting")
	}
	if status, body := call("GET", "/v1/vendor/payments", owner, ""); status != http.StatusOK || strings.TrimSpace(body) != "null" {
		t.Fatalf("GET after disconnect: %d %s, want null", status, body)
	}
}
