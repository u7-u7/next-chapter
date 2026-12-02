package types

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// InterviewTextValid preserves exact text; it neither trims nor normalizes.
// allowEmpty is for structural fields only: a skipped answer must separately be
// exactly empty, not whitespace. This grants no ownership or sending authority.
func InterviewTextValid(s string, maxRunes int, allowEmpty bool) bool {
	if maxRunes < 0 || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxRunes || (!allowEmpty && strings.TrimSpace(s) == "") {
		return false
	}
	for _, r := range s {
		if (unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r') || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}
func InterviewModeValid(s string) bool {
	return s == CareerInterviewTechnical || s == CareerInterviewProject || s == CareerInterviewBehavior || s == CareerInterviewHR
}
