package types

import "time"

// These domain contracts do not enable a runtime, persist records or authorize a send.
const (
	CareerInterviewTechnical         = "tech"
	CareerInterviewProject           = "project"
	CareerInterviewBehavior          = "behavior"
	CareerInterviewHR                = "hr"
	CareerInterviewQuestionOperation = "question"
	CareerInterviewFollowupOperation = "followup"
	CareerInterviewReviewOperation   = "review"
	CareerInterviewRubricVersion     = "interview-subjective-evidence-v1"
	CareerInterviewMaxQuestions      = 20
	CareerInterviewMaxQuestionRunes  = 2000
	CareerInterviewMaxAnswerRunes    = 8000
	CareerInterviewMaxSourceRunes    = 64000
	CareerInterviewMaxNarrativeRunes = 1500
	CareerInterviewMaxQuoteRunes     = 1000
	CareerInterviewMaxReferences     = 8
	CareerInterviewMaxInputBytes     = 1024 * 1024
	CareerInterviewMaxOutputBytes    = 64 * 1024
)

// Owner identity is server-derived and never accepted in public write DTOs.
// Basis pins immutable private resume/JD versions, not shared KB documents.
type CareerInterviewSession struct {
	ID        string           `json:"id"`
	TenantID  uint64           `json:"-"`
	SubjectID string           `json:"-"`
	Mode      string           `json:"mode"`
	Revision  int64            `json:"revision"`
	Status    string           `json:"status"` // draft, active, ended, cancelled; service owns transitions.
	Basis     CareerMatchBasis `json:"basis"`
	CreatedAt time.Time        `json:"created_at"`
	EndedAt   *time.Time       `json:"ended_at"`
}

// Source text is selected from a private pinned version by trusted preparation.
// The caller cannot invent source IDs, provenance or substitute current text.
type CareerInterviewSource struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // resume or job, exactly one of each in initial module.
	Text string `json:"text"`
}

// Messages are server-ordered, immutable transcript entries. Odd sequences are
// assistant/question; even sequences are user/answer or user/skipped. A skipped
// entry has empty Text and can never support a scored evidence reference.
type CareerInterviewMessage struct {
	ID       string `json:"id"`
	Sequence int    `json:"sequence"`
	Role     string `json:"role"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
}

// Input is the entire user-derived payload to disclose before each model call.
// Session ownership/pins/model fingerprint are verified separately by service.
type CareerInterviewInput struct {
	MemoryContext        *CareerInterviewMemoryContext `json:"memory_context,omitempty"`
	Operation            string                        `json:"operation"`
	Mode                 string                        `json:"mode"`
	SessionRevision      int64                         `json:"session_revision"`
	ExpectedNextSequence int                           `json:"expected_next_sequence"`
	Sources              []CareerInterviewSource       `json:"sources"`
	Transcript           []CareerInterviewMessage      `json:"transcript"`
	RubricVersion        string                        `json:"rubric_version"`
}

// Ranges use Unicode code points, [Start, End), never bytes or UTF-16. Quote
// must equal that exact original slice; no trimming/normalization is permitted.
type CareerInterviewSourceReference struct {
	SourceID string `json:"source_id"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Quote    string `json:"quote"`
}
type CareerInterviewAnswerReference struct {
	AnswerID string `json:"answer_id"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Quote    string `json:"quote"`
}

// Model output cannot supply IDs, roles, owner, sequences, tools or write paths.
// Server assigns the question message ID/sequence only on fenced completion.
type CareerInterviewQuestionOutput struct {
	Text             string                           `json:"text"`
	SourceReferences []CareerInterviewSourceReference `json:"source_references"`
	AnswerReferences []CareerInterviewAnswerReference `json:"answer_references"`
}

// All four dimensions are required exactly once: relevance, reasoning,
// evidence_specificity, communication. Assessment is subjective, not verified
// technical correctness, qualifications or hiring likelihood.
type CareerInterviewDimension struct {
	ID          string                           `json:"id"`
	Status      string                           `json:"status"` // assessed or insufficient_evidence.
	Score       *int                             `json:"score"`  // assessed: 0..4, insufficient_evidence: null.
	Assessment  string                           `json:"assessment"`
	Evidence    []CareerInterviewAnswerReference `json:"evidence"`
	Improvement string                           `json:"improvement"`
}
type CareerInterviewReviewOutput struct {
	RubricVersion  string                     `json:"rubric_version"`
	AssessmentKind string                     `json:"assessment_kind"` // exactly model_subjective.
	Dimensions     []CareerInterviewDimension `json:"dimensions"`
}

// Future transport state is distinct from session state. ConsumeSend must be
// atomic; consumed/unknown/cancelled delivery must never be automatically replayed.
// This record is a contract only; no persistence implementation is introduced.
type CareerInterviewGenerationRun struct {
	ID                      string    `json:"id"`
	SessionID               string    `json:"session_id"`
	SessionRevision         int64     `json:"session_revision"`
	ExpectedNextSequence    int       `json:"expected_next_sequence"`
	Operation               string    `json:"operation"`
	Status                  string    `json:"status"` // queued/running/succeeded/failed/cancelled/timed_out/unknown.
	ParentRunID             *string   `json:"parent_run_id"`
	DeliveryMayHaveOccurred bool      `json:"delivery_may_have_occurred"`
	DeadlineAt              time.Time `json:"deadline_at"`
}
