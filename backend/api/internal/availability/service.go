package availability

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/httpx"
)

// Error is a client-facing failure.
type Error struct {
	Status int
	Code   string
	Detail string
	Field  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

func invalid(field, msg string) *Error {
	return &Error{Status: 422, Code: "validation-failed", Field: field, Detail: field + " " + msg}
}

var days = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} // ISO weekday 1..7

const (
	maxSlotsPerDay   = 6
	slotGranularity  = 15 // minutes
	maxExceptionDays = 365
)

// Slot is a weekly window, e.g. {Day: "mon", Start: "09:00", End: "17:00"}.
type Slot struct {
	Day   string `json:"day"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// Exception changes availability on one date.
type Exception struct {
	ID        string  `json:"id"`
	Date      string  `json:"date"`
	Available bool    `json:"available"`
	Start     *string `json:"start"` // null = whole day
	End       *string `json:"end"`
	Note      string  `json:"note"`
}

// Availability is a buddy's schedule.
type Availability struct {
	Timezone   string      `json:"timezone"`
	Weekly     []Slot      `json:"weekly"`
	Exceptions []Exception `json:"exceptions"` // today onwards
}

// Service manages buddy availability.
type Service struct {
	pool *sql.DB
	now  func() time.Time
}

// NewService returns the availability service.
func NewService(pool *sql.DB) *Service { return &Service{pool: pool, now: time.Now} }

// parseClock reads "HH:MM" (24 h, "24:00" allowed as an end) into minutes.
func parseClock(field, s string, isEnd bool) (int, *Error) {
	var h, m int
	if len(s) != 5 || s[2] != ':' {
		return 0, invalid(field, "must be a 24-hour time like 09:30")
	}
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil || m > 59 || h > 24 || (h == 24 && (m != 0 || !isEnd)) {
		return 0, invalid(field, "must be a 24-hour time like 09:30")
	}
	mins := h*60 + m
	if mins%slotGranularity != 0 {
		return 0, invalid(field, fmt.Sprintf("must be on a %d-minute boundary", slotGranularity))
	}
	return mins, nil
}

func clock(mins int) string { return fmt.Sprintf("%02d:%02d", mins/60, mins%60) }

// timezone of the buddy's city, defaulting to India.
func (s *Service) timezone(ctx context.Context, q db.Querier, buddyID string) string {
	var tz string
	err := q.QueryRowContext(ctx, `
		SELECT c.timezone FROM profile.buddies b JOIN catalog.cities c ON c.id = b.city_id
		WHERE b.user_id = $1::uuid`, buddyID).Scan(&tz)
	if err != nil || tz == "" {
		return "Asia/Kolkata"
	}
	return tz
}

func (s *Service) today(tz string) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+1800)
	}
	n := s.now().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Get returns the buddy's weekly slots and upcoming exceptions.
func (s *Service) Get(ctx context.Context, buddyID string) (Availability, error) {
	a := Availability{Timezone: s.timezone(ctx, s.pool, buddyID), Weekly: []Slot{}, Exceptions: []Exception{}}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT weekday, start_minute, end_minute FROM availability.weekly_slots
		WHERE buddy_id = $1::uuid ORDER BY weekday, start_minute`, buddyID)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var d, st, en int
		if err := rows.Scan(&d, &st, &en); err != nil {
			return a, err
		}
		a.Weekly = append(a.Weekly, Slot{Day: days[d-1], Start: clock(st), End: clock(en)})
	}
	if err := rows.Err(); err != nil {
		return a, err
	}

	erows, err := s.pool.QueryContext(ctx, `
		SELECT id::text, on_date, available, start_minute, end_minute, note FROM availability.exceptions
		WHERE buddy_id = $1::uuid AND on_date >= $2 ORDER BY on_date, start_minute NULLS FIRST LIMIT 200`,
		buddyID, s.today(a.Timezone))
	if err != nil {
		return a, err
	}
	defer erows.Close()
	for erows.Next() {
		var e Exception
		var d time.Time
		var st, en sql.NullInt32
		if err := erows.Scan(&e.ID, &d, &e.Available, &st, &en, &e.Note); err != nil {
			return a, err
		}
		e.Date = d.Format("2006-01-02")
		if st.Valid {
			s1, s2 := clock(int(st.Int32)), clock(int(en.Int32))
			e.Start, e.End = &s1, &s2
		}
		a.Exceptions = append(a.Exceptions, e)
	}
	return a, erows.Err()
}

type minuteSlot struct{ day, start, end int }

// ReplaceWeekly replaces all weekly slots. An empty list clears them.
func (s *Service) ReplaceWeekly(ctx context.Context, buddyID string, slots []Slot) error {
	var parsed []minuteSlot
	perDay := map[int]int{}
	for i, sl := range slots {
		field := fmt.Sprintf("slots[%d]", i)
		d := -1
		for k, name := range days {
			if strings.EqualFold(sl.Day, name) {
				d = k + 1
			}
		}
		if d < 0 {
			return invalid(field+".day", "must be one of mon, tue, wed, thu, fri, sat, sun")
		}
		st, err := parseClock(field+".start", sl.Start, false)
		if err != nil {
			return err
		}
		en, err := parseClock(field+".end", sl.End, true)
		if err != nil {
			return err
		}
		if st >= en {
			return invalid(field, "must end after it starts")
		}
		if perDay[d]++; perDay[d] > maxSlotsPerDay {
			return invalid(field, fmt.Sprintf("is one too many: at most %d slots per day", maxSlotsPerDay))
		}
		parsed = append(parsed, minuteSlot{d, st, en})
	}
	sort.Slice(parsed, func(i, j int) bool {
		if parsed[i].day != parsed[j].day {
			return parsed[i].day < parsed[j].day
		}
		return parsed[i].start < parsed[j].start
	})
	for i := 1; i < len(parsed); i++ {
		if parsed[i].day == parsed[i-1].day && parsed[i].start < parsed[i-1].end {
			return &Error{Status: 422, Code: "slots-overlap", Field: "slots",
				Detail: fmt.Sprintf("%s slots %s-%s and %s-%s overlap", days[parsed[i].day-1],
					clock(parsed[i-1].start), clock(parsed[i-1].end), clock(parsed[i].start), clock(parsed[i].end))}
		}
	}
	return db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM availability.weekly_slots WHERE buddy_id = $1::uuid`, buddyID); err != nil {
			return err
		}
		for _, p := range parsed {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO availability.weekly_slots (buddy_id, weekday, start_minute, end_minute)
				VALUES ($1::uuid, $2, $3, $4)`, buddyID, p.day, p.start, p.end); err != nil {
				return err
			}
		}
		return nil
	})
}

// ExceptionInput adds a day off or extra hours on one date.
type ExceptionInput struct {
	Date      string
	Available bool
	Start     string // "" = whole day (only for unavailable)
	End       string
	Note      string
}

// AddException records a one-off change.
func (s *Service) AddException(ctx context.Context, buddyID string, in ExceptionInput) (Exception, error) {
	d, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return Exception{}, invalid("date", "must be a date in YYYY-MM-DD format")
	}
	today := s.today(s.timezone(ctx, s.pool, buddyID))
	if d.Before(today) || d.After(today.AddDate(0, 0, maxExceptionDays)) {
		return Exception{}, invalid("date", fmt.Sprintf("must be between today and %d days ahead", maxExceptionDays))
	}
	var st, en *int
	if in.Start != "" || in.End != "" {
		a, verr := parseClock("start", in.Start, false)
		if verr != nil {
			return Exception{}, verr
		}
		b, verr := parseClock("end", in.End, true)
		if verr != nil {
			return Exception{}, verr
		}
		if a >= b {
			return Exception{}, invalid("end", "must be after start")
		}
		st, en = &a, &b
	} else if in.Available {
		return Exception{}, invalid("start", "and end are required when adding extra hours")
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 200 {
		return Exception{}, invalid("note", "must be at most 200 characters")
	}
	e := Exception{Date: d.Format("2006-01-02"), Available: in.Available, Note: note}
	if st != nil {
		s1, s2 := clock(*st), clock(*en)
		e.Start, e.End = &s1, &s2
	}
	err = s.pool.QueryRowContext(ctx, `
		INSERT INTO availability.exceptions (buddy_id, on_date, available, start_minute, end_minute, note)
		VALUES ($1::uuid, $2, $3, $4, $5, $6) RETURNING id::text`,
		buddyID, d, in.Available, st, en, note).Scan(&e.ID)
	return e, err
}

// DeleteException removes one of the buddy's exceptions.
func (s *Service) DeleteException(ctx context.Context, buddyID, id string) error {
	if !httpx.ValidUUID(id) {
		return &Error{Status: 404, Code: "not-found", Detail: "no such exception"}
	}
	res, err := s.pool.ExecContext(ctx,
		`DELETE FROM availability.exceptions WHERE id = $1::uuid AND buddy_id = $2::uuid`, id, buddyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &Error{Status: 404, Code: "not-found", Detail: "no such exception"}
	}
	return nil
}

// WeeklySlotCount implements profile.SlotCounter.
func (s *Service) WeeklySlotCount(ctx context.Context, buddyID string) (int, error) {
	var n int
	err := s.pool.QueryRowContext(ctx,
		`SELECT count(*) FROM availability.weekly_slots WHERE buddy_id = $1::uuid`, buddyID).Scan(&n)
	return n, err
}
