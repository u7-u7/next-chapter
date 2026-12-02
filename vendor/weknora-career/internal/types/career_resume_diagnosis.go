package types

import "errors"

const (
	CareerResumeDiagnosisProtocol    = "career-resume-diagnosis/v1"
	CareerResumeDiagnosisRuleset     = "resume-evidence-checks-v1"
	CareerResumeDiagnosisMaxFindings = 100
)

var ErrCareerResumeDiagnosisLimit = errors.New("private resume diagnosis capacity exceeded")

type CareerResumeDiagnosisReviewPin struct {
	StructureID string `json:"structure_id"`
	Revision    int    `json:"revision"`
}
type CareerResumeDiagnosisWrite struct {
	ExtractionRunID string                          `json:"extraction_run_id"`
	Review          *CareerResumeDiagnosisReviewPin `json:"review,omitempty"`
}
type CareerResumeDiagnosisFinding struct {
	ID       string                    `json:"id"`
	Code     string                    `json:"code"`
	Category string                    `json:"category"`
	Message  string                    `json:"message"`
	ClaimID  *string                   `json:"claim_id"`
	Evidence []CareerStructureEvidence `json:"evidence"`
}
type CareerResumeDiagnosisSection struct {
	Kind  string `json:"kind"`
	State string `json:"state"` // identified | heading_only | not_identified
}

// Computed read-only from an immutable extraction and optional saved review.
// Findings are review aids, never employability scores or verified credentials.
type CareerResumeDiagnosis struct {
	ProtocolVersion string                          `json:"protocol_version"`
	RulesetVersion  string                          `json:"ruleset_version"`
	Mode            string                          `json:"mode"` // local_rules; no model call or diagnosis persistence
	Basis           CareerStructureBasis            `json:"basis"`
	Review          *CareerResumeDiagnosisReviewPin `json:"review"`
	TextRunes       int                             `json:"text_runes"`
	ScannedRunes    int                             `json:"scanned_runes"`
	FindingCount    int                             `json:"finding_count"`
	Truncated       bool                            `json:"truncated"`
	ProposedCount   int                             `json:"proposed_count"`
	ConfirmedCount  int                             `json:"confirmed_count"`
	RejectedCount   int                             `json:"rejected_count"`
	Sections        []CareerResumeDiagnosisSection  `json:"sections"`
	Findings        []CareerResumeDiagnosisFinding  `json:"findings"`
}
