package types

import "time"

type CareerVectorQueryIssue struct {
	Selections []CareerKnowledgeSearchSelection `json:"selections"`
	ModelID    string                           `json:"model_id"`
	Query      string                           `json:"query"`
	Mode       string                           `json:"mode"`
	TopK       int                              `json:"top_k"`
}
type CareerVectorQueryPrepare struct {
	CareerVectorQueryIssue
	ModelDigest, CredentialBinding, Provider, ModelName, Destination string
	Dimensions, MaxInputRunes                                        int
}
type CareerVectorQuery struct {
	ID                                                                        string `gorm:"type:uuid;primaryKey"`
	TenantID                                                                  uint64
	SubjectID                                                                 string
	ModelID, ModelDigest, CredentialBinding, Provider, ModelName, Destination string
	CredentialRevision                                                        int64
	QueryText, Mode, Status, ErrorCode                                        string
	Dimensions, TopK, SourceCount                                             int
	CreatedAt, ExpiresAt                                                      time.Time
	SendConsumedAt, DeadlineAt, CompletedAt                                   *time.Time
	RequestKey                                                                *string
}

func (CareerVectorQuery) TableName() string { return "career_vector_queries" }
func (CareerVectorQuery) String() string    { return "private vector query [redacted]" }
func (CareerVectorQuery) GoString() string  { return "private vector query [redacted]" }

type CareerVectorQuerySource struct {
	QueryID    string `gorm:"type:uuid;primaryKey"`
	PolicyID   string `gorm:"type:uuid;primaryKey"`
	TenantID   uint64
	SubjectID  string
	Generation int64
}

func (CareerVectorQuerySource) TableName() string { return "career_vector_query_sources" }

type CareerVectorQueryView struct {
	ID                      string                           `json:"id"`
	ModelID                 string                           `json:"model_id"`
	Provider                string                           `json:"provider"`
	ModelName               string                           `json:"model_name"`
	Destination             string                           `json:"destination"`
	Dimensions              int                              `json:"dimensions"`
	Query                   string                           `json:"query"`
	Mode                    string                           `json:"mode"`
	TopK                    int                              `json:"top_k"`
	Selections              []CareerKnowledgeSearchSelection `json:"selections"`
	Sources                 []CareerStructureBasis           `json:"sources"`
	Status                  string                           `json:"status"`
	ErrorCode               string                           `json:"error_code"`
	DeliveryMayHaveOccurred bool                             `json:"delivery_may_have_occurred"`
	CreatedAt               time.Time                        `json:"created_at"`
	ExpiresAt               time.Time                        `json:"expires_at"`
}

func (CareerVectorQueryView) String() string   { return "private query preview [redacted]" }
func (CareerVectorQueryView) GoString() string { return "private query preview [redacted]" }

type CareerVectorQueryDispatch struct {
	View     CareerVectorQueryView `json:"-"`
	Text     string                `json:"-"`
	Replayed bool                  `json:"-"`
}

func (CareerVectorQueryDispatch) String() string   { return "private query dispatch [redacted]" }
func (CareerVectorQueryDispatch) GoString() string { return "private query dispatch [redacted]" }

type CareerVectorHit struct {
	Citation         CareerNativeIndexHit `json:"citation"`
	VectorRank       *int                 `json:"vector_rank"`
	CosineSimilarity *float64             `json:"cosine_similarity"`
	KeywordRank      *int                 `json:"keyword_rank"`
	KeywordScore     *float64             `json:"keyword_score"`
}
type CareerVectorQueryResult struct {
	Query          CareerVectorQueryView `json:"query"`
	Available      bool                  `json:"available"`
	Reason         string                `json:"reason"`
	Ranking        string                `json:"ranking"`
	CandidateLimit int                   `json:"candidate_limit"`
	Hits           []CareerVectorHit     `json:"hits"`
}
type CareerEmbeddingProgress struct {
	Available     bool                     `json:"available"`
	Reason        string                   `json:"reason"`
	PolicyID      string                   `json:"policy_id"`
	ModelID       string                   `json:"model_id"`
	BatchSize     int                      `json:"batch_size"`
	IndexedChunks int                      `json:"indexed_chunks"`
	TotalChunks   int                      `json:"total_chunks"`
	NextOffset    *int                     `json:"next_offset"`
	Runs          []CareerEmbeddingRunView `json:"runs"`
}
type CareerVectorQueryCapabilities struct {
	Available bool                         `json:"available"`
	Hybrid    bool                         `json:"hybrid"`
	Reason    string                       `json:"reason"`
	Models    []CareerEmbeddingModelChoice `json:"models"`
}
