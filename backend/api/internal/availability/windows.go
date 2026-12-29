package availability

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// Window is a free stretch on one date, in minutes since midnight local time.
type Window struct {
	Start int `json:"-"`
	End   int `json:"-"`
}

// MarshalJSON writes {"start":"09:00","end":"12:00"}.
func (w Window) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"start": clock(w.Start), "end": clock(w.End)})
}

// Fits reports whether [start, start+minutes) lies inside the window, or,
// with start < 0, whether the window is at least minutes long.
func (w Window) Fits(start, minutes int) bool {
	if start < 0 {
		return w.End-w.Start >= minutes
	}
	return start >= w.Start && start+minutes <= w.End
}

type span struct{ start, end int }

// windowsFor combines weekly hours with the date's exceptions:
// a full-day "unavailable" clears the day, a partial one cuts it, and
// "available" adds hours.
func windowsFor(weekly, extra, blocked []span, dayOff bool) []Window {
	if dayOff {
		return nil
	}
	var all []span
	all = append(all, weekly...)
	all = append(all, extra...)
	slices.SortFunc(all, func(a, b span) int { return a.start - b.start })
	var merged []span
	for _, s := range all {
		if n := len(merged); n > 0 && s.start <= merged[n-1].end {
			merged[n-1].end = max(merged[n-1].end, s.end)
			continue
		}
		merged = append(merged, s)
	}
	for _, b := range blocked {
		var next []span
		for _, m := range merged {
			if b.end <= m.start || b.start >= m.end {
				next = append(next, m)
				continue
			}
			if m.start < b.start {
				next = append(next, span{m.start, b.start})
			}
			if b.end < m.end {
				next = append(next, span{b.end, m.end})
			}
		}
		merged = next
	}
	out := make([]Window, 0, len(merged))
	for _, m := range merged {
		out = append(out, Window{m.start, m.end})
	}
	return out
}

// Windows returns each buddy's free windows on date (a calendar date in
// the city's time zone). Buddies with nothing free are absent. Trips the
// buddy has accepted are subtracted (pending requests are not: they hold
// nothing until accepted). This reads booking.bookings directly, read-only.
func (s *Service) Windows(ctx context.Context, buddyIDs []string, date time.Time) (map[string][]Window, error) {
	out := map[string][]Window{}
	if len(buddyIDs) == 0 {
		return out, nil
	}
	ids, _ := json.Marshal(buddyIDs)
	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = 7 // ISO: Sunday is 7
	}
	weekly := map[string][]span{}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT buddy_id::text, start_minute, end_minute FROM availability.weekly_slots
		WHERE buddy_id IN (SELECT json_array_elements_text($1::json)::uuid) AND weekday = $2`, string(ids), weekday)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var sp span
		if err := rows.Scan(&id, &sp.start, &sp.end); err != nil {
			rows.Close()
			return nil, err
		}
		weekly[id] = append(weekly[id], sp)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	extra, blocked, dayOff := map[string][]span{}, map[string][]span{}, map[string]bool{}
	rows, err = s.pool.QueryContext(ctx, `
		SELECT buddy_id::text, available, start_minute, end_minute FROM availability.exceptions
		WHERE buddy_id IN (SELECT json_array_elements_text($1::json)::uuid) AND on_date = $2`,
		string(ids), date.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var avail bool
		var st, en *int
		if err := rows.Scan(&id, &avail, &st, &en); err != nil {
			return nil, err
		}
		switch {
		case !avail && st == nil:
			dayOff[id] = true
		case !avail:
			blocked[id] = append(blocked[id], span{*st, *en})
		default:
			extra[id] = append(extra[id], span{*st, *en})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Accepted trips, as minutes of that local day (clipped to the day).
	brows, err := s.pool.QueryContext(ctx, `
		SELECT b.buddy_id::text,
		       greatest(0, floor(extract(epoch FROM (b.start_at AT TIME ZONE c.timezone) - $2::date::timestamp) / 60))::int,
		       least(1440, ceil(extract(epoch FROM (b.end_at AT TIME ZONE c.timezone) - $2::date::timestamp) / 60))::int
		FROM booking.bookings b JOIN catalog.cities c ON c.id = b.city_id
		WHERE b.buddy_id IN (SELECT json_array_elements_text($1::json)::uuid)
		  AND b.status IN ('accepted', 'confirmed', 'in_progress')
		  AND (b.start_at AT TIME ZONE c.timezone) < $2::date + 1
		  AND (b.end_at AT TIME ZONE c.timezone) > $2::date
		  -- Same day widened by a day each side (any city's UTC offset fits),
		  -- so the bookings_no_double_booking GiST index narrows the scan.
		  AND tstzrange(b.start_at, b.end_at) &&
		      tstzrange(($2::date - 1)::timestamp AT TIME ZONE 'UTC', ($2::date + 2)::timestamp AT TIME ZONE 'UTC')`, string(ids), date.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	for brows.Next() {
		var id string
		var sp span
		if err := brows.Scan(&id, &sp.start, &sp.end); err != nil {
			return nil, err
		}
		blocked[id] = append(blocked[id], sp)
	}
	if err := brows.Err(); err != nil {
		return nil, err
	}
	for _, id := range buddyIDs {
		if w := windowsFor(weekly[id], extra[id], blocked[id], dayOff[id]); len(w) > 0 {
			out[id] = w
		}
	}
	return out, nil
}
