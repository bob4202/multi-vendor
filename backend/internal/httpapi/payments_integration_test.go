package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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

	"ecommerce/backend/internal/crypto"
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

	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	box, err := crypto.NewSecretBox(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	payments := payment.NewService(pool, payment.Registry{"fake": fake.New}, box, 5*time.Minute, logger).
		WithConnect("development", "")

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
	connect := func(key string) (int, string) {
		return call("PUT", "/v1/vendor/payments", owner, `{"provider":"fake","secret_key":"`+key+`"}`)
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

	// A rejected key: 422 on secret_key, and card stays off.
	if status, body := connect(fake.RejectedKey); status != http.StatusUnprocessableEntity || !strings.Contains(body, `"field":"secret_key"`) {
		t.Fatalf("rejected key: %d %s, want 422 on secret_key", status, body)
	}
	if checkoutOn() {
		t.Fatal("card is on after a rejected key")
	}

	// Connect: 200, the key never comes back, and GET shows it.
	firstKey := "fake_sk_test_first1234"
	status, body := connect(firstKey)
	if status != http.StatusOK || !strings.Contains(body, `"status":"active"`) || !strings.Contains(body, `"key_last4":"1234"`) {
		t.Fatalf("connect: %d %s", status, body)
	}
	if strings.Contains(body, firstKey) {
		t.Fatal("the key came back in the response")
	}
	if status, body := call("GET", "/v1/vendor/payments", manager, ""); status != http.StatusOK || !strings.Contains(body, `"key_last4":"1234"`) {
		t.Fatalf("manager GET: %d %s", status, body)
	}
	if !checkoutOn() {
		t.Fatal("card is off after connecting")
	}
	first, err := q.GetCurrentVendorPaymentAccount(ctx, vendor.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Connect a new key: the new account is active, the old one disabled.
	if status, body := connect("fake_sk_test_second5678"); status != http.StatusOK || !strings.Contains(body, `"key_last4":"5678"`) {
		t.Fatalf("reconnect: %d %s", status, body)
	}
	if old, err := q.GetVendorPaymentAccountCredentials(ctx, first.ID); err != nil || old.Status != "disabled" {
		t.Fatalf("old account after reconnect: %q %v, want disabled", old.Status, err)
	}

	// A manager may look but not change.
	if status, _ := call("PUT", "/v1/vendor/payments", manager, `{"provider":"fake","secret_key":"fake_sk_test_nope0000"}`); status != http.StatusForbidden {
		t.Errorf("manager PUT: %d, want 403", status)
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
