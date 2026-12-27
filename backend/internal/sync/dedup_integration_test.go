package sync

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
)

// TestCrossBranchProductDedup verifies the behavior the product model was
// specifically redesigned for: two branches selling the same physical
// product (matched by PLU) of one vendor collapse into one catalog row with branch-
// specific pricing, while a product with no PLU never merges with anything
// and re-syncing it doesn't create duplicate catalog rows.
func TestCrossBranchProductDedup(t *testing.T) {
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
	vendorID := testVendorID(t, ctx, q)

	// This test isn't exercising the per-branch product filter, so give both
	// branches an explicit product-ref allowlist covering every record they
	// upsert below - a branch with no filter configured skips every product.
	branchA, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "Test Branch A", Host: "test-branch-a-" + t.Name(), ApiUsername: "a", ApiKeyCipher: []byte("x"), IsActive: true, VendorID: vendorID, InventoryProvider: "fake",
		AllowedSecondaryDepartmentUuids: []string{},
		AllowedProductRefs:              []string{"a1", "a2"},
	})
	if err != nil {
		t.Fatalf("create branch A: %v", err)
	}
	branchB, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "Test Branch B", Host: "test-branch-b-" + t.Name(), ApiUsername: "b", ApiKeyCipher: []byte("x"), IsActive: true, VendorID: vendorID, InventoryProvider: "fake",
		AllowedSecondaryDepartmentUuids: []string{},
		AllowedProductRefs:              []string{"b1"},
	})
	if err != nil {
		t.Fatalf("create branch B: %v", err)
	}

	rawA1 := []byte(`{"uuid":"a1","plu":"1001","name":"Chicken Breast 1kg","barcode":"5000112","product_code":"CB1","department_uuid":"dept-meat","price1":599,"cost_price":400,"can_be_sold":true,"deleted":false,"last_modified":"2026-01-01T10:00:00Z"}`)
	rawB1 := []byte(`{"uuid":"b1","plu":"1001","name":"Chicken Breast 1kg","barcode":"5000112","product_code":"CB1","department_uuid":"dept-meat","price1":649,"cost_price":420,"can_be_sold":true,"deleted":false,"last_modified":"2026-01-01T11:00:00Z"}`)
	rawA2NoPLU := []byte(`{"uuid":"a2","plu":null,"name":"Glasgow Special Pie","department_uuid":"dept-bakery","price1":250,"cost_price":150,"can_be_sold":true,"deleted":false,"last_modified":"2026-01-01T10:00:00Z"}`)

	if _, _, err := upsertRawProduct(ctx, q, branchA, rawA1); err != nil {
		t.Fatalf("upsert A1: %v", err)
	}
	if _, _, err := upsertRawProduct(ctx, q, branchB, rawB1); err != nil {
		t.Fatalf("upsert B1: %v", err)
	}
	if _, _, err := upsertRawProduct(ctx, q, branchA, rawA2NoPLU); err != nil {
		t.Fatalf("upsert A2 (1st sync): %v", err)
	}
	// Simulate a re-sync of the same no-PLU record.
	if _, _, err := upsertRawProduct(ctx, q, branchA, rawA2NoPLU); err != nil {
		t.Fatalf("upsert A2 (2nd sync): %v", err)
	}

	var pluProductCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE plu = '1001'`).Scan(&pluProductCount); err != nil {
		t.Fatalf("count plu products: %v", err)
	}
	if pluProductCount != 1 {
		t.Errorf("expected exactly 1 canonical product for PLU 1001 across both branches, got %d", pluProductCount)
	}

	var linkedBranches int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM branch_products bp
		JOIN products p ON p.id = bp.product_id
		WHERE p.plu = '1001'`).Scan(&linkedBranches); err != nil {
		t.Fatalf("count branch links: %v", err)
	}
	if linkedBranches != 2 {
		t.Errorf("expected 2 branch_products rows (one per branch) linked to the shared product, got %d", linkedBranches)
	}

	var priceA, priceB int64
	if err := pool.QueryRow(ctx, `
		SELECT shop_price FROM branch_products bp JOIN products p ON p.id = bp.product_id
		WHERE p.plu = '1001' AND bp.branch_id = $1`, branchA.ID).Scan(&priceA); err != nil {
		t.Fatalf("get price A: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT shop_price FROM branch_products bp JOIN products p ON p.id = bp.product_id
		WHERE p.plu = '1001' AND bp.branch_id = $1`, branchB.ID).Scan(&priceB); err != nil {
		t.Fatalf("get price B: %v", err)
	}
	if priceA != 599 || priceB != 649 {
		t.Errorf("expected branch-specific prices 599/649, got %d/%d", priceA, priceB)
	}

	var noPLUProductCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE plu IS NULL AND name = 'Glasgow Special Pie'`).Scan(&noPLUProductCount); err != nil {
		t.Fatalf("count no-plu products: %v", err)
	}
	if noPLUProductCount != 1 {
		t.Errorf("expected re-syncing a no-PLU record to update the same row, not create a duplicate; got %d rows", noPLUProductCount)
	}

	// Another vendor with the same PLU gets its own product, and its sync
	// never renames the first vendor's product.
	other, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "dedup-other-" + strings.ToLower(uuid.NewString()[:8]), Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	branchC, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "Other Branch", Host: "test-branch-c-" + t.Name(), ApiUsername: "c", ApiKeyCipher: []byte("x"), IsActive: true, VendorID: other.ID, InventoryProvider: "fake",
		AllowedSecondaryDepartmentUuids: []string{}, AllowedProductRefs: []string{"c1"},
	})
	if err != nil {
		t.Fatalf("create branch C: %v", err)
	}
	rawC1 := []byte(`{"uuid":"c1","plu":"1001","name":"Other Shop Chicken","price1":700,"can_be_sold":true,"deleted":false,"last_modified":"2026-01-01T12:00:00Z"}`)
	if _, _, err := upsertRawProduct(ctx, q, branchC, rawC1); err != nil {
		t.Fatalf("upsert C1: %v", err)
	}
	var vendors int
	var nameA string
	if err := pool.QueryRow(ctx, `
		SELECT count(DISTINCT vendor_id), max(name) FILTER (WHERE vendor_id = $1)
		FROM products WHERE plu = '1001'`, vendorID).Scan(&vendors, &nameA); err != nil {
		t.Fatal(err)
	}
	if vendors != 2 || nameA != "Chicken Breast 1kg" {
		t.Errorf("PLU 1001: %d vendors, first vendor's name %q; want 2 and \"Chicken Breast 1kg\"", vendors, nameA)
	}
}

// TestSyncLeavesManualProductAlone: a branch sells a product typed in by
// hand, then the stock system sends the same PLU. The branch must still list
// it once, at the hand-typed price.
func TestSyncLeavesManualProductAlone(t *testing.T) {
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

	vendor, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "manual-wins-" + strings.ToLower(uuid.NewString()[:8]), Name: "Manual"})
	if err != nil {
		t.Fatal(err)
	}
	branch, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "Manual Branch", Host: "manual-" + vendor.Slug, ApiUsername: "m", ApiKeyCipher: []byte("x"), IsActive: true, VendorID: vendor.ID, InventoryProvider: "fake",
		AllowedSecondaryDepartmentUuids: []string{}, AllowedProductRefs: []string{"m1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		WITH p AS (INSERT INTO products (vendor_id, plu, name) VALUES ($1, '2002', 'Pie') RETURNING id)
		INSERT INTO branch_products (branch_id, product_id, source, shop_price)
		SELECT $2, p.id, 'manual', 350 FROM p`, vendor.ID, branch.ID); err != nil {
		t.Fatal(err)
	}

	raw := []byte(`{"uuid":"m1","plu":"2002","name":"Pie","price1":299,"can_be_sold":true,"deleted":false,"last_modified":"2026-01-01T10:00:00Z"}`)
	for range 2 { // a re-sync too
		if _, _, err := upsertRawProduct(ctx, q, branch, raw); err != nil {
			t.Fatalf("sync: %v", err)
		}
	}

	var rows int
	var price int64
	if err := pool.QueryRow(ctx, `
		SELECT count(*), max(shop_price) FROM branch_products
		WHERE branch_id = $1 AND deleted = false`, branch.ID).Scan(&rows, &price); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || price != 350 {
		t.Errorf("got %d live rows at %d, want 1 row at the hand-typed 350", rows, price)
	}
}
