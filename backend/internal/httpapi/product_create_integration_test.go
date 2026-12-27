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
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/platform"
	"ecommerce/backend/internal/portal"
)

// TestVendorCreateProduct: adding a product by hand through the real router.
// A vendor's branches share one product per PLU/barcode, other vendors never
// see it, and a double tap can't create two. Requires DATABASE_URL.
func TestVendorCreateProduct(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	queries := &queryCounter{}
	cfg.ConnConfig.Tracer = queries
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	q := db.New(pool)
	svc := portal.NewService(pool)
	suffix := strings.ToLower(uuid.NewString()[:8])
	const password = "integration-test-pw"

	newVendor := func(name string) db.Vendor {
		v, err := svc.CreateVendor(ctx, name+"-"+suffix, name)
		if err != nil {
			t.Fatalf("create vendor %s: %v", name, err)
		}
		return v
	}
	newBranch := func(vendorID uuid.UUID, name string) db.Branch {
		b, err := q.CreateBranch(ctx, db.CreateBranchParams{
			Name: name, Host: name + "-" + suffix, ApiUsername: "u", ApiKeyCipher: []byte("x"),
			IsActive: true, AllowedSecondaryDepartmentUuids: []string{}, AllowedProductRefs: []string{}, VendorID: vendorID, InventoryProvider: "fake",
		})
		if err != nil {
			t.Fatalf("create branch %s: %v", name, err)
		}
		return b
	}
	vendorA, vendorB := newVendor("pa"), newVendor("pb")
	a1, a2, b1 := newBranch(vendorA.ID, "pa1"), newBranch(vendorA.ID, "pa2"), newBranch(vendorB.ID, "pb1")

	srv := httptest.NewServer(NewRouter(Deps{
		Queries: q, Portal: svc, Platform: platform.NewService(pool),
		AdminKey: "admin-key", Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}))
	defer srv.Close()

	call := func(method, path, token, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("%s %s: %v", method, path, err)
			return 0, nil
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	login := func(vendorID uuid.UUID, role portal.Role, branches ...uuid.UUID) string {
		email := string(role) + "-" + uuid.NewString()[:8] + "@example.com"
		if _, _, err := svc.CreateUser(ctx, portal.CreateUserInput{
			VendorID: vendorID, Email: email, Name: string(role), Role: role, Password: password, BranchIDs: branches,
		}); err != nil {
			t.Fatalf("create %s: %v", role, err)
		}
		status, body := call("POST", "/v1/vendor/auth/login", "", `{"email":"`+email+`","password":"`+password+`"}`)
		if status != http.StatusOK {
			t.Fatalf("login %s: %d %v", role, status, body)
		}
		return body["token"].(string)
	}
	managerA := login(vendorA.ID, portal.RoleManager, a1.ID, a2.ID)
	staffA := login(vendorA.ID, portal.RoleStaff, a1.ID)
	managerB := login(vendorB.ID, portal.RoleManager, b1.ID)

	path := func(b db.Branch) string { return "/v1/vendor/branches/" + b.ID.String() + "/products" }
	const pie = `{"name":"  Grandma's Pie ","plu":"P-` + "1" + `","shop_price":350,"online_price":399}`

	// Created, with both prices and the trimmed name. The count covers the
	// whole request: session and branch checks, begin, lock, find, two
	// inserts, commit and the read-back. No query per item anywhere.
	queries.n.Store(0)
	status, body := call("POST", path(a1), managerA, pie)
	if status != http.StatusCreated {
		t.Fatalf("create: got %d %v", status, body)
	}
	if n := queries.n.Load(); n > maxCreateProductQueries {
		t.Errorf("create: %d queries, want at most %d", n, maxCreateProductQueries)
	}
	pieID := body["id"]
	if body["name"] != "Grandma's Pie" || body["shop_price"] != 350.0 || body["online_price"] != 399.0 || body["price"] != 399.0 {
		t.Errorf("create: unexpected body %v", body)
	}

	// Same branch again: 409. Another branch of the same vendor: reuses the product.
	if status, _ := call("POST", path(a1), managerA, pie); status != http.StatusConflict {
		t.Errorf("same branch again: got %d, want 409", status)
	}
	if status, body := call("POST", path(a2), managerA, pie); status != http.StatusCreated || body["id"] != pieID {
		t.Errorf("second branch: got %d id %v, want 201 and the same product %v", status, body["id"], pieID)
	}

	// Another vendor with the same PLU gets its own product, never vendor A's.
	if status, body := call("POST", path(b1), managerB, pie); status != http.StatusCreated || body["id"] == pieID {
		t.Errorf("other vendor: got %d id %v, want 201 and a new product", status, body["id"])
	}

	// Staff can't add products; a branch of another vendor is not found.
	if status, _ := call("POST", path(a1), staffA, pie); status != http.StatusForbidden {
		t.Errorf("staff: got %d, want 403", status)
	}
	if status, _ := call("POST", path(b1), managerA, pie); status != http.StatusNotFound {
		t.Errorf("other vendor's branch: got %d, want 404", status)
	}
	if status, body := call("GET", "/v1/vendor/me", managerA, ""); status != http.StatusOK ||
		body["permissions"].(map[string]any)["create_products"] != true {
		t.Errorf("me: manager should have create_products, got %d %v", status, body["permissions"])
	}

	for _, c := range []struct{ name, body, field string }{
		{"missing name", `{"name":"  ","shop_price":1}`, "name"},
		{"negative price", `{"name":"x","shop_price":-1}`, "shop_price"},
		{"no price", `{"name":"x"}`, "shop_price"},
		{"bad sold_by", `{"name":"x","shop_price":1,"sold_by":"box"}`, "sold_by"},
		{"long barcode", `{"name":"x","shop_price":1,"barcode":"` + strings.Repeat("9", 65) + `"}`, "barcode"},
		{"unknown category", `{"name":"x","shop_price":1,"category_id":"` + uuid.NewString() + `"}`, "category_id"},
	} {
		status, body := call("POST", path(a1), managerA, c.body)
		issues, _ := body["issues"].([]any)
		if status != http.StatusUnprocessableEntity || len(issues) == 0 || issues[0].(map[string]any)["field"] != c.field {
			t.Errorf("%s: got %d %v, want 422 on %s", c.name, status, body, c.field)
		}
	}
	if status, _ := call("POST", path(a1), managerA, `{"name":"x","shop_price":1,"vendor_id":"`+vendorB.ID.String()+`"}`); status != http.StatusBadRequest {
		t.Errorf("unknown field: got %d, want 400", status)
	}

	// The branch has an old, deleted synced row for a product: adding it by
	// hand works, and the answer shows the new live row, not the old one.
	var oldID uuid.UUID
	if err := pool.QueryRow(ctx, `
		WITH p AS (INSERT INTO products (vendor_id, plu, name) VALUES ($1, 'OLD-1', 'Old') RETURNING id)
		INSERT INTO branch_products (branch_id, product_id, source, external_id, shop_price, deleted)
		SELECT $2, p.id, 'fake', 'old-1', 100, true FROM p RETURNING product_id`, vendorA.ID, a1.ID).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	if status, body := call("POST", path(a1), managerA, `{"name":"Old","plu":"OLD-1","shop_price":250}`); status != http.StatusCreated ||
		body["id"] != oldID.String() || body["deleted"] != false || body["price"] != 250.0 {
		t.Errorf("re-add next to a deleted row: got %d %v, want 201, live, price 250", status, body)
	}

	// Double tap on a product with only a barcode (no PLU, so no unique key):
	// the vendor lock lets exactly one through.
	const tapped = `{"name":"Oat milk","barcode":"5000112000017","shop_price":120}`
	statuses := make([]int, 20)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Go(func() { statuses[i], _ = call("POST", path(a1), managerA, tapped) })
	}
	wg.Wait()
	created := 0
	for _, s := range statuses {
		if s == http.StatusCreated {
			created++
		} else if s != http.StatusConflict {
			t.Errorf("double tap: unexpected status %d", s)
		}
	}
	var products int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE vendor_id = $1 AND barcode = '5000112000017'`, vendorA.ID).Scan(&products); err != nil {
		t.Fatal(err)
	}
	if created != 1 || products != 1 {
		t.Errorf("double tap: %d created, %d products; want 1 and 1", created, products)
	}
}

// maxCreateProductQueries: measured 9 when written. Raise it only with a reason.
const maxCreateProductQueries = 9

// queryCounter counts every query a pool sends, to catch a query in a loop.
type queryCounter struct{ n atomic.Int64 }

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
