// Package dates has a calendar-date type for record dates ("as of"), which
// the API exchanges as YYYY-MM-DD, never as a timestamp: a record's date has
// no time zone, and rendering it as midnight UTC shifts it a day for
// readers west of Greenwich.
package dates

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// Date is a calendar date.
type Date struct{ time.Time }

// Of returns the date part of t (in t's location).
func Of(t time.Time) Date {
	y, m, d := t.Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// Parse reads YYYY-MM-DD.
func Parse(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, err
	}
	return Date{t}, nil
}

// String formats as YYYY-MM-DD.
func (d Date) String() string { return d.Format(time.DateOnly) }

// MarshalJSON implements json.Marshaler.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	p, err := Parse(s)
	if err != nil {
		return fmt.Errorf("dates: %q is not YYYY-MM-DD", s)
	}
	*d = p
	return nil
}

// Scan implements sql.Scanner (pgx uses it for date columns).
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		*d = Of(v)
		return nil
	case string:
		p, err := Parse(v)
		*d = p
		return err
	case nil:
		*d = Date{}
		return nil
	}
	return fmt.Errorf("dates: cannot scan %T", src)
}

// Value implements driver.Valuer.
func (d Date) Value() (driver.Value, error) { return d.String(), nil }
