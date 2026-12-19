package httpapi

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
)

// TestProductPrices: customers pay the online price when there is one, else
// the shop price. Only the portal listing shows both. Requires DATABASE_URL.
func TestProductPrices(t *testing.T) {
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

	vendor, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "prices-" + suffix, Name: "Prices"})
	if err != nil {
		t.Fatal(err)
	}
	branch, err := q.CreateBranch(ctx, db.CreateBranchParams{
		Name: "Prices", Host: "prices-" + suffix, ApiUsername: "u", ApiKeyCipher: []byte{1}, IsActive: true,
		VendorID: vendor.ID, InventoryProvider: "fake",
		AllowedSecondaryDepartmentUuids: []string{}, AllowedProductRefs: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	// "A" has only a shop price; "B" also has an online price.
	for _, p := range []struct {
		name   string
		online *int64
	}{{"A", nil}, {"B", ptr(int64(180))}} {
		if _, err := pool.Exec(ctx, `
			WITH p AS (INSERT INTO products (vendor_id, name) VALUES ($4, $2) RETURNING id)
			INSERT INTO branch_products (branch_id, product_id, source, shop_price, online_price)
			SELECT $1, p.id, 'manual', 150, $3 FROM p`, branch.ID, p.name, p.online, vendor.ID); err != nil {
			t.Fatal(err)
		}
	}

	s := &Server{queries: q}
	query := productQuery{Sort: "name_asc", Page: 1, PageSize: 10}

	portal, err := s.listBranchProducts(ctx, branch.ID, query, true)
	if err != nil {
		t.Fatal(err)
	}
	store, err := s.listBranchProducts(ctx, branch.ID, query, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(portal.Data) != 2 || len(store.Data) != 2 {
		t.Fatalf("got %d portal / %d store products, want 2 each", len(portal.Data), len(store.Data))
	}

	val := func(p *int64) int64 {
		if p == nil {
			return -1
		}
		return *p
	}
	for i, want := range []struct{ price, shop, online int64 }{{150, 150, -1}, {180, 150, 180}} {
		got := portal.Data[i]
		if val(got.Price) != want.price || val(got.ShopPrice) != want.shop || val(got.OnlinePrice) != want.online {
			t.Errorf("portal %s: price/shop/online = %d/%d/%d, want %d/%d/%d", *got.Name,
				val(got.Price), val(got.ShopPrice), val(got.OnlinePrice), want.price, want.shop, want.online)
		}
		st := store.Data[i]
		if val(st.Price) != want.price || st.ShopPrice != nil || st.OnlinePrice != nil {
			t.Errorf("store %s: price = %d, shop/online shown = %v/%v; want %d and neither shown",
				*st.Name, val(st.Price), st.ShopPrice != nil, st.OnlinePrice != nil, want.price)
		}
	}
}

func ptr[T any](v T) *T { return &v }
