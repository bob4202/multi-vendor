package payment_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/crypto"
	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

// notConnector is a provider that can take payments but can't be connected
// from the portal (no VerifyCredentials).
type notConnector struct{ payment.Provider }

func testRegistry() payment.Registry {
	return payment.Registry{
		"fake": fake.New,
		"plain": func(payment.Credentials) (payment.Provider, error) {
			return notConnector{}, nil
		},
	}
}

func testSecretBox(t *testing.T) *crypto.SecretBox {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	box, err := crypto.NewSecretBox(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func testService(t *testing.T, pool *pgxpool.Pool, appEnv string) *payment.Service {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return payment.NewService(pool, testRegistry(), testSecretBox(t), 0, logger).
		WithConnect(appEnv, "https://example.com")
}

// Every refusal happens before anything is saved, so these need no
// database: the service has none, and would fail if it tried.
func TestConnectAccountRefuses(t *testing.T) {
	tests := []struct {
		name      string
		appEnv    string
		provider  string
		key       string
		wantField string
	}{
		{"provider not offered", "development", "paypal", "fake_sk_test_12345678", "provider"},
		{"provider can't be connected", "development", "plain", "fake_sk_test_12345678", "provider"},
		{"no key", "development", "fake", "", "secret_key"},
		{"only spaces", "development", "fake", "           ", "secret_key"},
		{"too short", "development", "fake", "abc", "secret_key"},
		{"provider rejects the key", "development", "fake", fake.RejectedKey, "secret_key"},
		{"test key in production", "production", "fake", "fake_sk_test_12345678", "secret_key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := testService(t, nil, tt.appEnv)
			_, err := svc.ConnectAccount(context.Background(), payment.ConnectInput{
				VendorID: uuid.New(), UserID: uuid.New(), Provider: tt.provider, SecretKey: tt.key,
			})
			var ve *payment.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want a ValidationError, got %v", err)
			}
			if len(ve.Issues) != 1 || ve.Issues[0].Field != tt.wantField {
				t.Fatalf("issues = %+v, want one on %q", ve.Issues, tt.wantField)
			}
		})
	}
}

// The happy path saves the account. Requires DATABASE_URL (a migrated
// database).
func TestConnectAccountSaves(t *testing.T) {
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

	suffix := strings.ToLower(uuid.NewString()[:8])
	vendor, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-pay-" + suffix, Name: "Pay Test"})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}

	tests := []struct {
		name     string
		appEnv   string
		key      string
		wantLive bool
	}{
		// Spaces around a pasted key are trimmed before anything else.
		{"test key outside production", "development", "  fake_sk_test_abcd1234  ", false},
		{"live key in production", "production", "fake_sk_live_wxyz9876", true},
	}
	var previous uuid.UUID
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := testService(t, pool, tt.appEnv)
			acc, err := svc.ConnectAccount(ctx, payment.ConnectInput{
				VendorID: vendor.ID, Provider: "fake", SecretKey: tt.key,
			})
			if err != nil {
				t.Fatalf("ConnectAccount: %v", err)
			}
			key := strings.TrimSpace(tt.key)
			if acc.Status != "active" || acc.Live != tt.wantLive || acc.KeyLast4 != key[len(key)-4:] {
				t.Errorf("account = %+v", acc)
			}
			if acc.DisplayName != "Fake Test Shop" {
				t.Errorf("display name = %q, want the provider's", acc.DisplayName)
			}

			row, err := q.GetVendorPaymentAccountCredentials(ctx, acc.ID)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			if row.Status != "active" || row.WebhookSecretEnc == nil || row.Live != tt.wantLive || row.VendorID != vendor.ID {
				t.Errorf("row = status %s live %v vendor %s", row.Status, row.Live, row.VendorID)
			}
			if strings.Contains(string(row.SecretKeyEnc), key) {
				t.Error("the key is stored in plain text")
			}
			// Connecting again retires the vendor's earlier account.
			if previous != uuid.Nil {
				old, err := q.GetVendorPaymentAccountCredentials(ctx, previous)
				if err != nil || old.Status != "disabled" {
					t.Errorf("earlier account: status %q err %v, want disabled", old.Status, err)
				}
			}
			previous = acc.ID
		})
	}
}
