package payment_test

// A Connect account has no keys of its own. Every path that talks to the
// provider (checkout, jobs, reconcile) must use the shop's account, not
// try to decrypt a key. Requires DATABASE_URL.

import (
	"testing"

	"github.com/google/uuid"
)

func TestConnectAccountJobsUseShopAccount(t *testing.T) {
	e := newRefundEnv(t, 1000)
	acct := "acct_test_" + uuid.NewString()[:8]
	if _, err := e.pool.Exec(e.ctx, `UPDATE vendor_payment_accounts
		SET secret_key_enc = NULL, secret_key_last4 = NULL, webhook_id = NULL,
		    webhook_secret_enc = NULL, provider_account_id = $1
		WHERE id = $2`, acct, e.accountID); err != nil {
		t.Fatal(err)
	}

	job := e.queueRefund(400)
	e.runJobs()

	e.wantJobDone(job)
	if e.creds.ProviderAccountID != acct || e.creds.SecretKey != "" || e.creds.AccountID != e.accountID {
		t.Errorf("provider built with %+v, want the shop's account %s and no key", e.creds, acct)
	}
}
