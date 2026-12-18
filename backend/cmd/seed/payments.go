package main

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// seedPaymentAccount gives the vendor an active fake payment account, so
// checkout works locally. Like a Stripe Connect account it's only the
// shop's account id on the provider: no keys. Skips vendors that already
// have an active account (e.g. Stripe Connect set up through the portal).
func seedPaymentAccount(ctx context.Context, pool *pgxpool.Pool, vendorID uuid.UUID) (bool, error) {
	shop := "acct_fake_" + strings.ReplaceAll(vendorID.String(), "-", "")
	tag, err := pool.Exec(ctx, `
		INSERT INTO vendor_payment_accounts (vendor_id, provider, live, display_name, provider_account_id, status)
		SELECT $1, 'fake', false, 'Fake Test Shop', $2, 'active'
		WHERE NOT EXISTS (
			SELECT 1 FROM vendor_payment_accounts WHERE vendor_id = $1 AND status = 'active'
		)`,
		vendorID, shop,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
