// Package engage sends the notifications people opt into and admins write:
// meal-time ideas and offers, campaigns, and trip reminders. It also keeps
// each user's notification preferences and records opens and button taps.
//
// Bookings, payments, chat and SOS notifications are sent by package
// notification as those events happen; this package only adds to them.
package engage

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Audience chooses who gets a campaign. Empty fields don't filter.
type Audience struct {
	Roles            []string `json:"roles,omitempty"`            // traveller, buddy
	Interests        []string `json:"interests,omitempty"`        // any of them
	Locales          []string `json:"locales,omitempty"`          // en, hi, te
	HasWishlist      bool     `json:"hasWishlist,omitempty"`      // saved at least one place
	JoinedWithinDays int      `json:"joinedWithinDays,omitempty"` // new users
	NoTripForDays    int      `json:"noTripForDays,omitempty"`    // no booking request in that long
}

// ParseAudience reads and checks an audience; nil or {} means everyone.
func ParseAudience(raw []byte) (Audience, error) {
	var a Audience
	if len(raw) == 0 || string(raw) == "null" {
		return a, nil
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, fmt.Errorf("audience: %w", err)
	}
	return a, a.Validate()
}

// Validate reports the first thing wrong with the audience.
func (a Audience) Validate() error {
	for _, r := range a.Roles {
		if r != "traveller" && r != "buddy" {
			return fmt.Errorf("audience: role must be traveller or buddy")
		}
	}
	for _, l := range a.Locales {
		if !slices.Contains([]string{"en", "hi", "te"}, l) {
			return fmt.Errorf("audience: language must be en, hi or te")
		}
	}
	if len(a.Interests) > 20 {
		return fmt.Errorf("audience: at most 20 interests")
	}
	for _, i := range a.Interests {
		if strings.TrimSpace(i) == "" || len(i) > 60 {
			return fmt.Errorf("audience: interests must be 1 to 60 characters")
		}
	}
	if a.JoinedWithinDays < 0 || a.JoinedWithinDays > 365 || a.NoTripForDays < 0 || a.NoTripForDays > 365 {
		return fmt.Errorf("audience: days must be between 0 and 365")
	}
	return nil
}

// where returns SQL conditions on the users table aliased u, with
// placeholders numbered from next. Values never go into the SQL text.
func (a Audience) where(next int) (string, []any) {
	var conds []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", next+len(args)-1)
	}
	if len(a.Roles) > 0 {
		conds = append(conds, "u.roles && "+arg(pgArray(a.Roles))+"::text[]")
	}
	if len(a.Locales) > 0 {
		conds = append(conds, "u.locale = ANY("+arg(pgArray(a.Locales))+"::text[])")
	}
	if len(a.Interests) > 0 {
		p := arg(pgArray(a.Interests))
		conds = append(conds, "(EXISTS (SELECT 1 FROM profile.travellers t WHERE t.user_id = u.id AND t.interests && "+p+"::text[])"+
			" OR EXISTS (SELECT 1 FROM profile.buddies b WHERE b.user_id = u.id AND b.interests && "+p+"::text[]))")
	}
	if a.HasWishlist {
		conds = append(conds, "EXISTS (SELECT 1 FROM booking.wishlist_items w WHERE w.user_id = u.id)")
	}
	if a.JoinedWithinDays > 0 {
		conds = append(conds, "u.created_at > now() - make_interval(days => "+arg(a.JoinedWithinDays)+"::int)")
	}
	if a.NoTripForDays > 0 {
		conds = append(conds, "NOT EXISTS (SELECT 1 FROM booking.bookings bk WHERE bk.traveller_id = u.id AND bk.created_at > now() - make_interval(days => "+
			arg(a.NoTripForDays)+"::int))")
	}
	if len(conds) == 0 {
		return "true", nil
	}
	return strings.Join(conds, " AND "), args
}

// pgArray writes a text[] literal; elements are quoted and escaped.
func pgArray(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		q[i] = `"` + s + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}
