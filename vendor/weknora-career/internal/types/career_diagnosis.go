package types

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	CareerDiagnosisProtocol  = "career-whole-resume-diagnosis/v1"
	TypeCareerDiagnosis      = "career:private_resume_diagnosis"
	CareerDiagnosisMaxLeaves = 544
	CareerDiagnosisMaxCalls  = 1087
	CareerDiagnosisMaxBytes  = 64 << 20
)

var (
	ErrCareerDiagnosisInvalid     = errors.New("invalid private resume diagnosis")
	ErrCareerDiagnosisUnavailable = errors.New("private resume diagnosis unavailable")
	ErrCareerDiagnosisLimit       = errors.New("private resume diagnosis capacity exceeded")
)

type CareerDiagnosisProfile struct {
	ContextWindow   int `json:"context_window"`
	MaxInputBytes   int `json:"max_input_bytes"`
	CoreBytes       int `json:"core_bytes"`
	MaxOutputTokens int `json:"max_output_tokens"`
}
type CareerDiagnosisRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}
type CareerDiagnosisPlan struct {
	Protocol         string                 `json:"protocol"`
	TextRunes        int                    `json:"text_runes"`
	TextBytes        int                    `json:"text_bytes"`
	TextSHA256       string                 `json:"text_sha256"`
	Cores            []CareerDiagnosisRange `json:"cores"`
	ReviewCores      []CareerDiagnosisRange `json:"review_cores"`
	ReviewRunes      int                    `json:"review_runes"`
	ReviewBytes      int                    `json:"review_bytes"`
	ReviewTextSHA256 string                 `json:"review_text_sha256"`
	MaxCalls         int                    `json:"max_calls"`
}
type CareerDiagnosisChoice struct {
	ID          string                 `json:"id"`
	Provider    string                 `json:"provider"`
	ModelName   string                 `json:"model_name"`
	Destination string                 `json:"destination"`
	Profile     CareerDiagnosisProfile `json:"profile"`
}
type CareerDiagnosisCapabilities struct {
	Available bool                    `json:"available"`
	Reason    string                  `json:"reason"`
	Models    []CareerDiagnosisChoice `json:"models"`
}
type CareerDiagnosisCreateWrite struct {
	ExtractionRunID string                          `json:"extraction_run_id"`
	Review          *CareerResumeDiagnosisReviewPin `json:"review,omitempty"`
	ModelID         string                          `json:"model_id"`
	IdempotencyKey  string                          `json:"idempotency_key"`
}
type CareerDiagnosisConfirmWrite struct {
	Approved       bool   `json:"approved"`
	IdempotencyKey string `json:"idempotency_key"`
}
type CareerDiagnosisEvidence struct {
	CareerStructureEvidence
	Kind           string `json:"kind"`
	ReviewID       string `json:"review_id,omitempty"`
	ReviewRevision int    `json:"review_revision,omitempty"`
}
type CareerDiagnosisSource struct {
	Original *CareerStructureSource
	Review   *CareerStructure
}
type CareerDiagnosisFinding struct {
	ID              string                    `json:"id"`
	CallID          string                    `json:"call_id"`
	Category        string                    `json:"category"`
	Message         string                    `json:"message"`
	Suggestion      string                    `json:"suggestion"`
	Scope           string                    `json:"scope"`
	Evidence        []CareerDiagnosisEvidence `json:"evidence"`
	SemanticSupport string                    `json:"semantic_support"`
}
type CareerDiagnosisResult struct {
	Protocol string                   `json:"protocol"`
	Complete bool                     `json:"complete"`
	Summary  string                   `json:"summary"`
	Findings []CareerDiagnosisFinding `json:"findings"`
}
type CareerDiagnosisChild struct {
	ID     string                `json:"id"`
	Result CareerDiagnosisResult `json:"result"`
}
type CareerDiagnosisInput struct {
	Channel  string                          `json:"channel"`
	Protocol string                          `json:"protocol"`
	CallID   string                          `json:"call_id"`
	Kind     string                          `json:"kind"`
	Basis    CareerStructureBasis            `json:"basis"`
	Core     *CareerDiagnosisRange           `json:"core"`
	Text     string                          `json:"text,omitempty"`
	Review   *CareerResumeDiagnosisReviewPin `json:"review,omitempty"`
	Children []CareerDiagnosisChild          `json:"children"`
}
type CareerDiagnosisCallView struct {
	ID                      string                `json:"id"`
	Kind                    string                `json:"kind"`
	Channel                 string                `json:"channel"`
	Position                int                   `json:"position"`
	Core                    *CareerDiagnosisRange `json:"core"`
	Children                []string              `json:"children"`
	Status                  string                `json:"status"`
	SafeCode                string                `json:"safe_code"`
	DeliveryMayHaveOccurred bool                  `json:"delivery_may_have_occurred"`
	Summary                 string                `json:"summary"`
	CreatedAt               time.Time             `json:"created_at"`
	FinishedAt              *time.Time            `json:"finished_at"`
}
type CareerDiagnosisReport struct {
	ID                   string                          `json:"id"`
	Basis                CareerStructureBasis            `json:"basis"`
	Review               *CareerResumeDiagnosisReviewPin `json:"review"`
	ReviewText           string                          `json:"review_text"`
	Model                CareerDiagnosisChoice           `json:"model"`
	Plan                 CareerDiagnosisPlan             `json:"plan"`
	Status               string                          `json:"status"`
	CoverageComplete     bool                            `json:"coverage_complete"`
	CompletedReviewRunes int                             `json:"completed_review_runes"`
	CompletedRunes       int                             `json:"completed_runes"`
	UnknownCalls         int                             `json:"unknown_calls"`
	Calls                []CareerDiagnosisCallView       `json:"calls"`
	Summary              string                          `json:"summary"`
	ReviewRevision       int                             `json:"review_revision"`
	CreatedAt            time.Time                       `json:"created_at"`
	ExpiresAt            time.Time                       `json:"expires_at"`
}
type CareerDiagnosisIntentView struct {
	ID           string                    `json:"id"`
	ReportID     string                    `json:"report_id"`
	CallID       string                    `json:"call_id"`
	Model        CareerDiagnosisChoice     `json:"model"`
	Messages     []CareerGenerationMessage `json:"messages,omitempty"`
	ExactPayload json.RawMessage           `json:"exact_payload,omitempty"`
	CreatedAt    time.Time                 `json:"created_at"`
	ExpiresAt    time.Time                 `json:"expires_at"`
	Consumed     bool                      `json:"consumed"`
}
type CareerDiagnosisDecision struct {
	FindingID string `json:"finding_id"`
	Status    string `json:"status"`
}
type CareerDiagnosisReview struct {
	ReportID  string                    `json:"report_id"`
	Revision  int                       `json:"revision"`
	Decisions []CareerDiagnosisDecision `json:"decisions"`
	CreatedAt time.Time                 `json:"created_at"`
}
type CareerDiagnosisReviewWrite struct {
	ExpectedRevision int                       `json:"expected_review_revision"`
	Decisions        []CareerDiagnosisDecision `json:"decisions"`
}
