package types

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func applicationText(s string, max int, required bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max || (required && strings.TrimSpace(s) == "") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}
func ApplicationStageValid(s string) bool {
	return s == "saved" || s == "applied" || s == "interview" || s == "offer" || s == "accepted" || s == "rejected" || s == "withdrawn"
}
func applicationTime(t *time.Time) (*time.Time, error) {
	if t == nil {
		return nil, nil
	}
	v := t.UTC().Truncate(time.Microsecond)
	if v.Year() < 1 || v.Year() > 9999 {
		return nil, ErrCareerApplicationInvalid
	}
	return &v, nil
}

// NormalizeApplicationFields preserves text and canonicalizes timestamps before
// both hashing and persistence, so idempotency is independent of display offset.
func NormalizeApplicationFields(in CareerApplicationFields) (CareerApplicationFields, error) {
	if !applicationText(in.Company, 200, true) || !applicationText(in.Role, 200, true) || !applicationText(in.City, 100, false) || !applicationText(in.Notes, 4000, false) || !ApplicationStageValid(in.Stage) {
		return in, ErrCareerApplicationInvalid
	}
	var e error
	in.AppliedAt, e = applicationTime(in.AppliedAt)
	return in, e
}
func NormalizeApplicationItemFields(in CareerApplicationItemFields) (CareerApplicationItemFields, error) {
	if !applicationText(in.Title, 200, true) || !applicationText(in.Notes, 4000, false) {
		return in, ErrCareerApplicationInvalid
	}
	switch in.Kind {
	case "interview":
		if in.Interview == nil || in.Offer != nil || in.Todo != nil {
			return in, ErrCareerApplicationInvalid
		}
		v := *in.Interview
		if !applicationText(v.Location, 500, false) || (v.Status != "scheduled" && v.Status != "completed" && v.Status != "cancelled") || v.StartsAt.IsZero() || v.EndsAt.IsZero() || len(v.Timezone) > 100 || (v.Timezone != "UTC" && !strings.Contains(v.Timezone, "/")) {
			return in, ErrCareerApplicationInvalid
		}
		if _, e := time.LoadLocation(v.Timezone); e != nil {
			return in, ErrCareerApplicationInvalid
		}
		start, e := applicationTime(&v.StartsAt)
		if e != nil {
			return in, e
		}
		end, e := applicationTime(&v.EndsAt)
		if e != nil || !end.After(*start) {
			return in, ErrCareerApplicationInvalid
		}
		v.StartsAt = *start
		v.EndsAt = *end
		in.Interview = &v
	case "offer":
		if in.Offer == nil || in.Interview != nil || in.Todo != nil {
			return in, ErrCareerApplicationInvalid
		}
		v := *in.Offer
		if !applicationText(v.Details, 4000, false) || (v.Status != "pending" && v.Status != "accepted" && v.Status != "declined" && v.Status != "expired") {
			return in, ErrCareerApplicationInvalid
		}
		var e error
		v.Deadline, e = applicationTime(v.Deadline)
		if e != nil {
			return in, e
		}
		in.Offer = &v
	case "todo":
		if in.Todo == nil || in.Interview != nil || in.Offer != nil {
			return in, ErrCareerApplicationInvalid
		}
		v := *in.Todo
		if v.Status != "open" && v.Status != "done" && v.Status != "cancelled" {
			return in, ErrCareerApplicationInvalid
		}
		var e error
		v.DueAt, e = applicationTime(v.DueAt)
		if e != nil {
			return in, e
		}
		in.Todo = &v
	default:
		return in, ErrCareerApplicationInvalid
	}
	return in, nil
}
func ApplicationItemState(in CareerApplicationItemFields) string {
	switch in.Kind {
	case "interview":
		if in.Interview != nil {
			return in.Interview.Status
		}
	case "offer":
		if in.Offer != nil {
			return in.Offer.Status
		}
	case "todo":
		if in.Todo != nil {
			return in.Todo.Status
		}
	}
	return ""
}
