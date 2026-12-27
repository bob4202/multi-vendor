package portal

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

// ProductInput is a product typed in by hand. Money is in pence.
type ProductInput struct {
	Name        string     `json:"name"`
	CategoryID  *uuid.UUID `json:"category_id"`
	PLU         *string    `json:"plu"`
	SKU         *string    `json:"sku"`
	Barcode     *string    `json:"barcode"`
	ShopPrice   *int64     `json:"shop_price"`
	OnlinePrice *int64     `json:"online_price"` // nil = customers pay shop_price
	CostPrice   *int64     `json:"cost_price"`
	SoldBy      string     `json:"sold_by"`   // "item" (default) or "weight"
	Available   *bool      `json:"available"` // nil = true
}

var (
	ErrBranchSellsProduct = errors.New("this branch already sells this product")
	ErrProductChanged     = errors.New("this product was just added by a sync, please try again")
)

const (
	maxProductNameLen = 200
	maxProductCodeLen = 64 // PLU, SKU, barcode; PLU and barcode are indexed
)

// CreateProduct adds a product to one branch. It first looks in the vendor's
// own catalogue for the same PLU or barcode and reuses that product, so the
// vendor's branches share one row; otherwise it creates one. vendorID must
// come from the session, never from the request.
func (s *Service) CreateProduct(ctx context.Context, vendorID, branchID uuid.UUID, in ProductInput) (uuid.UUID, error) {
	name := strings.TrimSpace(in.Name)
	plu, sku, barcode := trimmedOrNil(in.PLU), trimmedOrNil(in.SKU), trimmedOrNil(in.Barcode)
	soldBy := in.SoldBy
	if soldBy == "" {
		soldBy = "item"
	}

	var issues []Issue
	if name == "" {
		issues = append(issues, Issue{"name", "Name is required"})
	} else if utf8.RuneCountInString(name) > maxProductNameLen {
		issues = append(issues, Issue{"name", "Name must be 200 characters or fewer"})
	}
	for _, p := range []struct {
		field string
		v     *int64
	}{{"shop_price", in.ShopPrice}, {"online_price", in.OnlinePrice}, {"cost_price", in.CostPrice}} {
		if p.v != nil && *p.v < 0 {
			issues = append(issues, Issue{p.field, "Price can't be negative"})
		}
	}
	for _, c := range []struct {
		field string
		v     *string
	}{{"plu", plu}, {"sku", sku}, {"barcode", barcode}} {
		if c.v != nil && utf8.RuneCountInString(*c.v) > maxProductCodeLen {
			issues = append(issues, Issue{c.field, "Must be 64 characters or fewer"})
		}
	}
	if in.ShopPrice == nil && in.OnlinePrice == nil {
		issues = append(issues, Issue{"shop_price", "Add a shop price or an online price"})
	}
	if soldBy != "item" && soldBy != "weight" {
		issues = append(issues, Issue{"sold_by", "Sold by must be item or weight"})
	}
	if len(issues) > 0 {
		return uuid.Nil, &ValidationError{Issues: issues}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	// A double tap or a second tab waits here, then finds the first product.
	if _, err := q.LockVendor(ctx, vendorID); err != nil {
		return uuid.Nil, err
	}

	productID, err := uuid.Nil, pgx.ErrNoRows
	if plu != nil || barcode != nil {
		productID, err = q.FindVendorProduct(ctx, db.FindVendorProductParams{VendorID: vendorID, Plu: plu, Barcode: barcode})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		var category pgtype.UUID
		if in.CategoryID != nil {
			category = pgtype.UUID{Bytes: *in.CategoryID, Valid: true}
		}
		productID, err = q.CreateManualProduct(ctx, db.CreateManualProductParams{
			VendorID: vendorID, Plu: plu, Name: &name, Sku: sku, Barcode: barcode, CategoryID: category,
		})
		if isForeignKeyViolation(err) {
			return uuid.Nil, &ValidationError{Issues: []Issue{{"category_id", "Unknown category"}}}
		}
		if isUniqueViolation(err) { // the sync added this PLU a moment ago
			return uuid.Nil, ErrProductChanged
		}
	}
	if err != nil {
		return uuid.Nil, err
	}

	_, err = q.CreateManualBranchProduct(ctx, db.CreateManualBranchProductParams{
		BranchID: branchID, ProductID: productID,
		ShopPrice: in.ShopPrice, OnlinePrice: in.OnlinePrice, CostPrice: in.CostPrice,
		SoldBy: soldBy, Available: in.Available == nil || *in.Available,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrBranchSellsProduct
	}
	if err != nil {
		return uuid.Nil, err
	}
	return productID, tx.Commit(ctx)
}
