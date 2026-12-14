package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/mail"
	"ecommerce/backend/internal/payment"
)

// sendAlerts emails due payment alerts to every platform admin and the
// vendor's owners, with the same retries and give-up as sendBatch.
func (w *Worker) sendAlerts(ctx context.Context) (int, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	q := w.queries.WithTx(tx)

	rows, err := q.ClaimDuePaymentAlerts(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		sendErr := w.deliverAlert(ctx, q, row)
		switch {
		case sendErr == nil:
			err = q.MarkPaymentAlertSent(ctx, db.MarkPaymentAlertSentParams{ID: row.ID})
		case row.Attempts+1 >= maxAttempts:
			w.logger.Error("giving up on payment alert", "id", row.ID, "kind", row.Kind, "vendor_id", row.VendorID, "error", sendErr)
			msg := sendErr.Error()
			err = q.MarkPaymentAlertSent(ctx, db.MarkPaymentAlertSentParams{ID: row.ID, LastError: &msg})
		default:
			w.logger.Warn("payment alert failed, will retry", "id", row.ID, "kind", row.Kind, "error", sendErr)
			backoff := time.Duration(1<<row.Attempts) * time.Minute
			msg := sendErr.Error()
			err = q.MarkPaymentAlertRetry(ctx, db.MarkPaymentAlertRetryParams{
				ID: row.ID, LastError: &msg,
				NextAttemptAt: pgtype.Timestamptz{Time: time.Now().Add(backoff), Valid: true},
			})
		}
		if err != nil {
			return 0, err
		}
	}
	return len(rows), tx.Commit(ctx)
}

// deliverAlert sends one alert to each recipient, looked up now so a new
// admin or owner gets it too.
// shortcut: one failed recipient retries the whole row, so the others may
// get it twice; track sends per recipient if that ever annoys anyone.
func (w *Worker) deliverAlert(ctx context.Context, q *db.Queries, row db.ClaimDuePaymentAlertsRow) error {
	to, err := q.ListPaymentAlertRecipients(ctx, row.VendorID)
	if err != nil {
		return fmt.Errorf("load recipients: %w", err)
	}
	if len(to) == 0 {
		return errors.New("no active platform admin or owner to email")
	}
	msg := composeAlert(row)
	for _, addr := range to {
		msg.To = addr
		if err := w.mail.Send(ctx, msg); err != nil {
			return fmt.Errorf("send to %s: %w", addr, err)
		}
	}
	return nil
}

type alertDetail struct {
	Message string `json:"message"`
	Amount  *int64 `json:"amount"`
	JobKind string `json:"job_kind"`
	By      string `json:"by"` // key alerts: "Name (email)" of the portal user
}

// alertLocation is the time zone key alerts are written in: a payment key
// belongs to the vendor, not one branch, so there's no branch time zone.
var alertLocation = func() *time.Location {
	if l, err := time.LoadLocation("Europe/London"); err == nil {
		return l
	}
	return time.UTC
}()

// composeAlert writes what went wrong, where, and what to do about it.
func composeAlert(row db.ClaimDuePaymentAlertsRow) mail.Message {
	var d alertDetail
	_ = json.Unmarshal(row.Detail, &d)

	place := row.VendorName
	if row.BranchName != nil {
		place += " – " + *row.BranchName
	}
	ref := "?"
	if row.OrderReference != nil {
		ref = *row.OrderReference
	}
	amount := "the payment"
	if d.Amount != nil {
		amount = payment.FormatPence(*d.Amount)
	}

	var subject, what, todo string
	switch {
	case row.Kind == "account_invalid":
		subject = "Payment problem: card payments are off for " + row.VendorName
		what = fmt.Sprintf("The payment provider refused %s's key, so card payments are off.", row.VendorName)
		todo = "The owner must connect a new key in the vendor portal, Payments page. Card payments are off until then."
	case row.Kind == "capture_failed":
		subject = fmt.Sprintf("Payment problem: couldn't take %s for order %s (%s)", amount, ref, place)
		what = fmt.Sprintf("We couldn't take %s from the customer's card for order %s, and stopped trying.", amount, ref)
		todo = "Don't hand the order over until it's paid. Try the charge again from the order page in the vendor portal. If it keeps failing, contact the customer."
	case d.JobKind == "refund":
		subject = fmt.Sprintf("Payment problem: refund of %s failed for order %s (%s)", amount, ref, place)
		what = fmt.Sprintf("We couldn't refund %s to the customer for order %s, and stopped trying.", amount, ref)
		todo = "The customer hasn't had this money back. Check the payment in the payment provider's dashboard, then refund it there or try again from the order page in the vendor portal."
	case row.Kind == "key_connected":
		subject = "Payment key connected for " + row.VendorName
		what = fmt.Sprintf("A payment key was connected for %s in the vendor portal.", row.VendorName)
		todo = "If this wasn't you, contact us, and revoke the key in the payment provider's dashboard."
	case row.Kind == "key_changed":
		subject = "Payment key changed for " + row.VendorName
		what = fmt.Sprintf("The payment key for %s was changed in the vendor portal.", row.VendorName)
		todo = "If this wasn't you, contact us, and revoke the new key in the payment provider's dashboard."
	case row.Kind == "key_removed":
		subject = "Payment key removed for " + row.VendorName
		what = fmt.Sprintf("The payment key for %s was removed in the vendor portal, so card payments are off.", row.VendorName)
		todo = "If this wasn't you, contact us. If it was, connect a new key on the Payments page soon: no branch can take card orders until then."
	default: // void
		subject = fmt.Sprintf("Payment problem: couldn't release the card hold for order %s (%s)", ref, place)
		what = fmt.Sprintf("We couldn't release the hold on the customer's card for order %s, and stopped trying.", ref)
		todo = "The customer's money is still held. Release the hold in the payment provider's dashboard; if nobody does, the bank drops it after a few days."
	}

	lines := []string{what, "Shop: " + row.VendorName}
	if strings.HasPrefix(row.Kind, "key_") {
		by := d.By
		if by == "" {
			by = "not a portal user"
		}
		lines = append(lines, "By: "+by,
			"When: "+row.CreatedAt.Time.In(alertLocation).Format("Mon 2 Jan 2006, 15:04 MST"))
	}
	if row.BranchName != nil {
		lines = append(lines, "Branch: "+*row.BranchName)
	}
	if row.OrderReference != nil {
		lines = append(lines, "Order: "+*row.OrderReference)
	}
	if d.Amount != nil {
		lines = append(lines, "Amount: "+amount)
	}
	if d.Message != "" {
		lines = append(lines, "Error: "+d.Message)
	}
	lines = append(lines, "What to do: "+todo)

	return mail.Message{
		Subject: subject,
		Text:    strings.Join(lines, "\n\n") + "\n",
		HTML:    toHTML(lines, "", "Payment alert"),
	}
}
