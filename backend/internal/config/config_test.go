package config

import (
	"strings"
	"testing"
)

func TestLoadStripe(t *testing.T) {
	tests := []struct {
		name, providers, key, secret, env string
		wantErr                           string // empty = ok
	}{
		{"fake needs no stripe", "fake", "", "", "development", ""},
		{"missing key", "stripe", "", "whsec_x", "development", "STRIPE_SECRET_KEY"},
		{"missing webhook secret", "stripe", "sk_test_abc", "", "development", "STRIPE_CONNECT_WEBHOOK_SECRET"},
		{"production test key", "stripe", "sk_test_abc", "whsec_x", "production", "test key"},
		{"production live key", "stripe", "sk_live_abc", "whsec_x", "production", ""},
		{"development test key", "stripe", "sk_test_abc", "whsec_x", "development", ""},
		{"fake in production", "stripe,fake", "sk_live_abc", "whsec_x", "production", "fake in production"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://x")
			t.Setenv("ADMIN_API_KEY", "admin")
			t.Setenv("STOREFRONT_API_KEY", strings.Repeat("s", 32))
			t.Setenv("APP_ENCRYPTION_KEY", "enc")
			t.Setenv("APP_ENV", tt.env)
			t.Setenv("PAYMENT_PROVIDERS", tt.providers)
			t.Setenv("STRIPE_SECRET_KEY", tt.key)
			t.Setenv("STRIPE_CONNECT_WEBHOOK_SECRET", tt.secret)
			t.Setenv("PORTAL_BASE_URL", "https://portal.example.test")

			cfg, err := Load()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.StripeSecretKey != tt.key {
					t.Fatalf("StripeSecretKey = %q, want %q", cfg.StripeSecretKey, tt.key)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want one mentioning %q", err, tt.wantErr)
			}
			if tt.key != "" && strings.Contains(err.Error(), tt.key) {
				t.Fatalf("error leaks the key: %v", err)
			}
		})
	}
}

func TestCheckPortalBaseURL(t *testing.T) {
	tests := []struct {
		raw, env string
		ok       bool
	}{
		{"https://shop.example.com", "production", true},
		{"https://shop.example.com/", "production", true},
		{"http://localhost:3000", "development", true},
		{"http://shop.example.com", "production", false},
		{"", "development", false},
		{"shop.example.com", "development", false},
		{"javascript:alert(1)", "development", false},
		{"https://shop.example.com/vendor", "development", false},
		{"https://shop.example.com?next=evil", "development", false},
		{"https://user@shop.example.com", "development", false},
	}
	for _, tt := range tests {
		err := checkPortalBaseURL(tt.raw, tt.env)
		if (err == nil) != tt.ok {
			t.Errorf("checkPortalBaseURL(%q, %s) = %v, want ok=%v", tt.raw, tt.env, err, tt.ok)
		}
	}
}
