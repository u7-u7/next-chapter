package types

import (
	"fmt"
	"io"
	"time"
)

// CareerSourceTextSnapshot is repository-built authorization evidence. It is
// never bound from requests or serialized in responses; Text is exact output.
// Membership fields describe the currently verified membership, not the old
// parser admission. Re-reading must reauthorize every field before delivery.
type CareerSourceTextSnapshot struct {
	TenantID            uint64    `json:"-"`
	SubjectID           string    `json:"-"`
	DocumentKind        string    `json:"-"`
	DocumentID          string    `json:"-"`
	VersionID           string    `json:"-"`
	RunID               string    `json:"-"`
	SourceSHA256        string    `json:"-"`
	ParserVersion       string    `json:"-"`
	Text                string    `json:"-"`
	TextSHA256          string    `json:"-"`
	MembershipID        uint64    `json:"-"`
	MembershipUpdatedAt time.Time `json:"-"`
	UserUpdatedAt       time.Time `json:"-"`
}

func (CareerSourceTextSnapshot) String() string   { return "CareerSourceTextSnapshot{redacted}" }
func (CareerSourceTextSnapshot) GoString() string { return "CareerSourceTextSnapshot{redacted}" }
func (CareerSourceTextSnapshot) Format(s fmt.State, verb rune) {
	_, _ = io.WriteString(s, "CareerSourceTextSnapshot{redacted}")
}
