package api

import "time"

// Atom formats a timestamp the way Pterodactyl's transformers do
// (Carbon::toAtomString in UTC): 2024-01-02T15:04:05+00:00.
// A nil time becomes JSON null.
func Atom(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format("2006-01-02T15:04:05-07:00")
	return &s
}

// AtomValue is Atom for a non-nullable time.
func AtomValue(t time.Time) string { return *Atom(&t) }

// LaravelDate formats a timestamp the way Eloquent serializes dates in
// toArray(): 2024-01-02T15:04:05.000000Z.
func LaravelDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format("2006-01-02T15:04:05.000000Z")
	return &s
}

// AtomLocal is Carbon::toAtomString without converting to UTC, as used by
// a few Pterodactyl transformers (databases, database hosts).
func AtomLocal(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02T15:04:05-07:00")
	return &s
}
