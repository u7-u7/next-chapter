package types

// Empty operation preserves the original ordering protocol and receipt shape.
const CareerGenerationRewrite = "rewrite"

type CareerRewriteOptions struct {
	Operation            string   `json:"operation,omitempty"`
	RewriteTargetIDs     []string `json:"rewrite_target_ids,omitempty"`
	BaseApprovedID       *string  `json:"base_approved_id,omitempty"`
	IncludeRewriteReason bool     `json:"include_rewrite_reason,omitempty"`
}
type CareerGenerationMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Units distinguish the original extraction from user-confirmed or already
// approved wording. A valid citation is not proof of semantic support.
type CareerRewriteSourceUnit struct {
	ID               string                   `json:"id"`
	Kind             string                   `json:"kind"`
	ClaimID          string                   `json:"claim_id"`
	Text             string                   `json:"text"`
	OriginalEvidence *CareerStructureEvidence `json:"original_evidence,omitempty"`
}
type CareerRewriteReference struct {
	UnitID string `json:"unit_id"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Quote  string `json:"quote"`
}
type CareerRewriteEvidenceLink struct {
	Start      int                      `json:"start"`
	End        int                      `json:"end"`
	References []CareerRewriteReference `json:"references"`
}
type CareerRewriteSuggestion struct {
	BlockID         string                      `json:"block_id"`
	ClaimID         string                      `json:"claim_id"`
	BeforeText      string                      `json:"before_text"`
	BeforeSHA256    string                      `json:"before_sha256"`
	ProposedText    string                      `json:"proposed_text"`
	EvidenceLinks   []CareerRewriteEvidenceLink `json:"evidence_links"`
	SourceUnits     []CareerRewriteSourceUnit   `json:"source_units"`
	Status          string                      `json:"status"`
	SemanticSupport string                      `json:"semantic_support"`
	Reason          string                      `json:"reason,omitempty"`
}

// Rendered text is separate from the immutable original claim. Its origin never
// upgrades a model suggestion to a source-literal or independently verified fact.
type CareerApprovedTextMember struct {
	ClaimID string `json:"claim_id"`
	Text    string `json:"text"`
	Origin  string `json:"origin"`
}
type CareerApprovedTextBlock struct {
	ID      string                     `json:"id"`
	Members []CareerApprovedTextMember `json:"members"`
}
type CareerApprovedRewriteDocument struct {
	SchemaVersion  string                    `json:"schema_version"`
	BaseApprovedID *string                   `json:"base_approved_id,omitempty"`
	Blocks         []CareerApprovedTextBlock `json:"blocks"`
}
type CareerApprovedTextView struct {
	Version       CareerApprovedComposition `json:"version"`
	Blocks        []CareerApprovedTextBlock `json:"blocks"`
	ContentSHA256 string                    `json:"content_sha256"`
}
