package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/crypto"
	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/inventory"
	inventoryfake "ecommerce/backend/internal/inventory/fake"
	"ecommerce/backend/internal/platform"
	"ecommerce/backend/internal/portal"
	syncpkg "ecommerce/backend/internal/sync"
)

// TestStorefrontHost: the storefront app's one key serves every store, and the address
// the customer used (X-Store-Host) picks the branch through its storefront
// URL. Two branches can't share an address. Requires DATABASE_URL.
func TestStorefrontHost(t *testing.T) {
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
	const adminKey = "test-admin-key"
	const storefrontKey = "test-storefront-key-0123456789abcdef"
	suffix := strings.ToLower(uuid.NewString()[:8])
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	box, err := crypto.NewSecretBox(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	engine := syncpkg.NewEngine(pool, box, inventory.Registry{inventoryfake.Name: inventoryfake.New}, logger)
	srv := httptest.NewServer(NewRouter(Deps{
		Queries: q, SecretBox: box, Engine: engine, Portal: portal.NewService(pool), Platform: platform.NewService(pool),
		AdminKey: adminKey, StorefrontKey: storefrontKey, Logger: logger,
	}))
	defer srv.Close()

	call := func(method, path string, h map[string]string, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range h {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	admin := map[string]string{"X-Admin-Key": adminKey}

	status, body := call("POST", "/v1/admin/vendors", admin, `{"slug":"host-`+suffix+`","name":"Host `+suffix+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create vendor: %d %v", status, body)
	}
	vendorID := body["id"].(string)
	newBranch := func(name, url string) (int, map[string]any) {
		return call("POST", "/v1/admin/branches", admin,
			`{"name":"`+name+`","host":"`+name+`-`+suffix+`","api_username":"u","api_key":"k","vendor_id":"`+vendorID+`","allowed_secondary_department_uuids":["d"],"storefront_url":"`+url+`"}`)
	}

	// Mixed case and a port: the host is kept lower-case, without the port.
	leedsHost := "leeds-" + suffix + ".test"
	status, body = newBranch("leeds", "https://Leeds-"+suffix+".test:8443/")
	if status != http.StatusCreated {
		t.Fatalf("create leeds: %d %v", status, body)
	}
	leedsID := body["id"].(string)
	if got := body["storefront_url"]; got != "https://leeds-"+suffix+".test:8443" {
		t.Errorf("storefront_url = %v, want it lower-case with no trailing slash", got)
	}
	status, body = newBranch("york", "https://york-"+suffix+".test")
	if status != http.StatusCreated {
		t.Fatalf("create york: %d %v", status, body)
	}
	yorkID := body["id"].(string)

	// Same host on another branch (another port and scheme don't count).
	status, body = newBranch("dup", "http://LEEDS-"+suffix+".test")
	if status != http.StatusUnprocessableEntity || !strings.Contains(asJSON(body), "storefront_url") {
		t.Errorf("duplicate address: got %d %v, want 422 on storefront_url", status, body)
	}
	// A path would never be served: the storefront runs from the root.
	status, _ = newBranch("path", "https://path-"+suffix+".test/shop")
	if status != http.StatusUnprocessableEntity {
		t.Errorf("address with a path: got %d, want 422", status)
	}

	// The check itself: which branch does each request get?
	s := &Server{queries: q, storefrontKey: storefrontKey, logger: logger}
	h := s.requireStorefrontKey(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := branchFromContext(r.Context())
		_, _ = io.WriteString(w, b.ID.String())
	}))
	get := func(key, host string) (int, string) {
		req := httptest.NewRequest("GET", "/v1/store/branch", nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if host != "" {
			req.Header.Set(storeHostHeader, host)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	for _, tc := range []struct {
		name, key, host string
		wantStatus      int
		wantBranch      string
	}{
		{"leeds", storefrontKey, leedsHost, 200, leedsID},
		{"leeds, any case and port", storefrontKey, "LEEDS-" + suffix + ".test:3000", 200, leedsID},
		{"york", storefrontKey, "york-" + suffix + ".test", 200, yorkID},
		{"unknown address", storefrontKey, "nowhere-" + suffix + ".test", 404, ""},
		{"no address", storefrontKey, "", 400, ""},
		{"wrong key", "not-the-key", leedsHost, 401, ""},
		{"no key", "", leedsHost, 401, ""},
	} {
		status, got := get(tc.key, tc.host)
		if status != tc.wantStatus {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, status, tc.wantStatus, got)
			continue
		}
		if tc.wantBranch != "" && got != tc.wantBranch {
			t.Errorf("%s: got branch %s, want %s", tc.name, got, tc.wantBranch)
		}
	}

	// A turned-off branch is not found, like an unknown address.
	if _, err := pool.Exec(ctx, `UPDATE branches SET is_active = false WHERE id = $1`, yorkID); err != nil {
		t.Fatal(err)
	}
	if status, _ := get(storefrontKey, "york-"+suffix+".test"); status != http.StatusNotFound {
		t.Errorf("inactive branch: got %d, want 404", status)
	}

	// A server with no key set refuses everything, even an empty key.
	s.storefrontKey = ""
	if status, _ := get("", leedsHost); status != http.StatusUnauthorized {
		t.Errorf("no key on either side: got %d, want 401", status)
	}
	if status, _ := get(storefrontKey, leedsHost); status != http.StatusUnauthorized {
		t.Errorf("key not set on the server: got %d, want 401", status)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
