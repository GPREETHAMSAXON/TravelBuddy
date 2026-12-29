package privacy

import (
	"context"
	"database/sql"
	"fmt"
)

// eraseStatements remove what a deleted account no longer needs (DPDP right
// to erasure). The users row itself is anonymised by identity; this is the
// rest. Deliberately kept, as records the law or other people rely on:
// bookings, payments, refunds, payouts and the ledger (tax and RBI record
// keeping); chat messages and reviews (the other party's record, shown as
// "Deleted user"); consent records; SOS incidents (deleted with their
// locations on the safety schedule); identity-verification cases (their
// images go on the KYC schedule; the ID fingerprint stops a banned person
// re-registering); the audit log.
var eraseStatements = []string{
	`DELETE FROM profile.travellers WHERE user_id = $1::uuid`,
	`DELETE FROM profile.buddies WHERE user_id = $1::uuid`,
	`DELETE FROM availability.weekly_slots WHERE buddy_id = $1::uuid`,
	`DELETE FROM availability.exceptions WHERE buddy_id = $1::uuid`,
	// Other people's phone numbers: no reason to keep them.
	`DELETE FROM safety.emergency_contacts WHERE user_id = $1::uuid`,
	`DELETE FROM booking.wishlist_items WHERE user_id = $1::uuid`,
	`DELETE FROM booking.cart_items WHERE user_id = $1::uuid`,
	`DELETE FROM platform.notifications WHERE user_id = $1::uuid`,
	`DELETE FROM assistant.sessions WHERE user_id = $1::uuid`, // and their messages and feedback
	`DELETE FROM assistant.usage_daily WHERE user_id = $1::uuid`,
	`DELETE FROM identity.mfa_totp WHERE user_id = $1::uuid`,
	`DELETE FROM identity.mfa_recovery_codes WHERE user_id = $1::uuid`,
	`DELETE FROM identity.session_mfa WHERE user_id = $1::uuid`,
	// A deleted buddy can't be found or booked anyway; drop the badge too.
	`UPDATE verification.badges SET revoked_at = now() WHERE user_id = $1::uuid AND revoked_at IS NULL`,
}

// EraseInTx runs inside the account-deletion transaction.
func EraseInTx(ctx context.Context, tx *sql.Tx, userID string) error {
	for _, q := range eraseStatements {
		if _, err := tx.ExecContext(ctx, q, userID); err != nil {
			return fmt.Errorf("erase: %w", err)
		}
	}
	return nil
}
