package types

import "time"

// HTTP can select only a source policy, model and deterministic batch offset.
// Content, dimensions, digests, recipient and ownership are server-derived.
type CareerEmbeddingIssue struct {
	PolicyID   string `json:"policy_id"`
	Generation int64  `json:"generation"`
	ModelID    string `json:"model_id"`
	Offset     int    `json:"offset"`
}
type CareerEmbeddingText struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}
type CareerEmbeddingIntentView struct {
	ID string `json:"id"`
	CareerEmbeddingIssue
	Provider                     string                `json:"provider"`
	ModelName                    string                `json:"model_name"`
	Destination                  string                `json:"destination"`
	Dimensions                   int                   `json:"dimensions"`
	TotalChunks                  int                   `json:"total_chunks"`
	Source                       CareerStructureBasis  `json:"source"`
	ExactPayload                 []CareerEmbeddingText `json:"exact_payload"`
	CreatedAt                    time.Time             `json:"created_at"`
	ExpiresAt                    time.Time             `json:"expires_at"`
	Consumed                     bool                  `json:"consumed"`
	RunID                        *string               `json:"run_id"`
	PriorDeliveryMayHaveOccurred bool                  `json:"prior_delivery_may_have_occurred"`
}
type CareerEmbeddingRunView struct {
	ID                      string `json:"id"`
	IntentID                string `json:"intent_id"`
	Status                  string `json:"status"`
	ErrorCode               string `json:"error_code"`
	DeliveryMayHaveOccurred bool   `json:"delivery_may_have_occurred"`
	IndexedChunks           int    `json:"indexed_chunks"`
	TotalChunks             int    `json:"total_chunks"`
	SourceComplete          bool   `json:"source_complete"`
}
type CareerEmbeddingIntent struct {
	ID                                                                    string `gorm:"type:uuid;primaryKey"`
	TenantID                                                              uint64
	SubjectID                                                             string
	PolicyID                                                              string `gorm:"type:uuid"`
	Generation                                                            int64
	ModelID, ModelDigest, PayloadDigest, Provider, ModelName, Destination string
	CredentialBinding                                                     string
	CredentialRevision                                                    int64
	Dimensions, BatchSize, BatchOffset, ChunkCount, TextRunes             int
	SpanStarts                                                            []int `gorm:"serializer:json;type:jsonb"`
	CreatedAt, ExpiresAt                                                  time.Time
	ConsumedAt                                                            *time.Time
	RunID                                                                 *string `gorm:"type:uuid"`
}

func (CareerEmbeddingIntent) TableName() string { return "career_embedding_intents" }

type CareerEmbeddingRun struct {
	ID                                                  string `gorm:"type:uuid;primaryKey"`
	TenantID                                            uint64
	SubjectID                                           string
	IntentID                                            string `gorm:"type:uuid"`
	ModelID, ModelDigest, RequestKey, Status, ErrorCode string
	SendConsumedAt, DeadlineAt                          time.Time
	CompletedAt                                         *time.Time
}

func (CareerEmbeddingRun) TableName() string { return "career_embedding_runs" }

// Internal admission, never bound from JSON. Network clients receive texts only
// after a committed source/member/consent/budget check, outside the transaction.
type CareerEmbeddingPrepare struct {
	CareerEmbeddingIssue
	ModelDigest, Provider, ModelName, Destination string
	CredentialBinding                             string
	Dimensions, BatchSize, MaxInputRunes          int
}
type CareerEmbeddingDispatch struct {
	Run      CareerEmbeddingRunView `json:"-"`
	Texts    []string               `json:"-"`
	Replayed bool                   `json:"-"`
}

func (CareerEmbeddingDispatch) String() string     { return "private embedding dispatch [redacted]" }
func (CareerEmbeddingDispatch) GoString() string   { return "private embedding dispatch [redacted]" }
func (CareerEmbeddingIntentView) String() string   { return "private embedding preview [redacted]" }
func (CareerEmbeddingIntentView) GoString() string { return "private embedding preview [redacted]" }

type CareerEmbeddingCapabilities struct {
	Available bool                         `json:"available"`
	Reason    string                       `json:"reason"`
	Models    []CareerEmbeddingModelChoice `json:"models"`
}
type CareerEmbeddingModelChoice struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	ModelName   string `json:"model_name"`
	Destination string `json:"destination"`
	Dimensions  int    `json:"dimensions"`
	BatchSize   int    `json:"batch_size"`
}
