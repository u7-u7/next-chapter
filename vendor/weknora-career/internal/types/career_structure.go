package types

import "time"

const (
	CareerStructureSchemaVersion     = "career-structure-v1"
	CareerStructureRulesetVersion    = "literal-sections-v1"
	CareerStructureMaxClaims         = 200
	CareerStructureMaxValueRunes     = 4000
	CareerStructureMaxEvidence       = 5
	CareerStructureMaxRevisions      = 50
	CareerStructureMaxSetsPerVersion = 20
	CareerStructureMaxSnapshotBytes  = 1024 * 1024
	CareerStructureMaxOwnerBytes     = 100 * 1024 * 1024
)

// CareerStructureBasis is server-derived from one owned immutable version and,
// for resumes, one successful extraction run. Hashes cover exact UTF-8 bytes.
type CareerStructureBasis struct {
	DocumentID       string  `json:"document_id"`
	VersionID        string  `json:"version_id"`
	DocumentKind     string  `json:"document_kind"`
	SourceSHA256     string  `json:"source_sha256"`
	TextSHA256       string  `json:"text_sha256"`
	SourceProvenance string  `json:"source_provenance"`
	ExtractionRunID  *string `json:"extraction_run_id"`
	ParserVersion    *string `json:"parser_version"`
	SchemaVersion    string  `json:"schema_version"`
	RulesetVersion   string  `json:"ruleset_version"`
}

// Offsets are Unicode code points, never bytes or UTF-16 units, [Start, End).
type CareerStructureEvidenceInput struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type CareerStructureEvidence struct {
	Start       int             `json:"start"`
	End         int             `json:"end"`
	Quote       string          `json:"quote"`
	QuoteSHA256 string          `json:"quote_sha256"`
	Locators    []SourceLocator `json:"locators"`
	Coverage    string          `json:"coverage"`
}

// Inputs deliberately omit all authority/provenance/quote/hash/rule fields.
// HTTP decoding must reject unknown fields, not silently discard them.
type CareerStructureClaimInput struct {
	ID       string                         `json:"id"`
	GroupID  string                         `json:"group_id"`
	Kind     string                         `json:"kind"`
	Field    string                         `json:"field"`
	Value    string                         `json:"value"`
	Status   string                         `json:"status"`
	Evidence []CareerStructureEvidenceInput `json:"evidence"`
}

type CareerStructureClaim struct {
	ID          string                    `json:"id"`
	GroupID     string                    `json:"group_id"`
	Kind        string                    `json:"kind"`
	Field       string                    `json:"field"`
	Value       string                    `json:"value"`
	Status      string                    `json:"status"`
	Evidence    []CareerStructureEvidence `json:"evidence"`
	Origin      string                    `json:"origin"`
	EvidenceUse string                    `json:"evidence_use"`
	RuleID      *string                   `json:"rule_id"`
}

type CareerStructureDiagnostic struct {
	Code    string  `json:"code"`
	ClaimID *string `json:"claim_id"`
	Message string  `json:"message"`
}

type CareerStructure struct {
	ID          string                      `json:"id"`
	Basis       CareerStructureBasis        `json:"basis"`
	Revision    int                         `json:"revision"`
	CreatedAt   time.Time                   `json:"created_at"`
	UpdatedAt   time.Time                   `json:"updated_at"`
	Claims      []CareerStructureClaim      `json:"claims"`
	Diagnostics []CareerStructureDiagnostic `json:"diagnostics"`
}

type CareerStructureCreateWrite struct {
	ExtractionRunID *string `json:"extraction_run_id"`
	IdempotencyKey  string  `json:"idempotency_key"`
}

type CareerStructureReviewWrite struct {
	ExpectedRevision int                         `json:"expected_revision"`
	Claims           []CareerStructureClaimInput `json:"claims"`
}

type CareerStructureSummary struct {
	ID             string               `json:"id"`
	Basis          CareerStructureBasis `json:"basis"`
	Revision       int                  `json:"revision"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	ClaimCount     int                  `json:"claim_count"`
	ConfirmedCount int                  `json:"confirmed_count"`
}

type CareerStructureRevisionSummary struct {
	Revision       int       `json:"revision"`
	CreatedAt      time.Time `json:"created_at"`
	ClaimCount     int       `json:"claim_count"`
	ConfirmedCount int       `json:"confirmed_count"`
}
