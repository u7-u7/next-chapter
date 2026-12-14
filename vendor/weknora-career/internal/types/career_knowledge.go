package types

import "time"

type CareerKnowledgeCapabilities struct {
	Available         bool   `json:"available"`
	Reason            string `json:"reason"`
	Keyword           bool   `json:"keyword"`
	Vector            bool   `json:"vector"`
	Hybrid            bool   `json:"hybrid"`
	QuestionAnswering bool   `json:"question_answering"`
}

// Metadata only. Expired/revoked authority never carries original source basis
// or title; an old policy must not become a capability for reading private text.
type CareerKnowledgeSource struct {
	PolicyID      string                `json:"policy_id"`
	Generation    int64                 `json:"generation"`
	Status        string                `json:"status"`
	Authority     string                `json:"authority"`
	IndexState    string                `json:"index_state"`
	Source        *CareerStructureBasis `json:"source"`
	Title         string                `json:"title"`
	ChunkCount    int                   `json:"chunk_count"`
	SearchBlocked bool                  `json:"search_blocked"`
	CreatedAt     time.Time             `json:"created_at"`
}

type CareerKnowledgePublish struct {
	DocumentKind    string  `json:"document_kind"`
	DocumentID      string  `json:"document_id"`
	VersionID       string  `json:"version_id"`
	ExtractionRunID *string `json:"extraction_run_id,omitempty"`
	ExplicitConfirm bool    `json:"explicit_confirm"`
	IdempotencyKey  string  `json:"idempotency_key"`
}
type CareerKnowledgeSearchSelection struct {
	PolicyID   string `json:"policy_id"`
	Generation int64  `json:"generation"`
}
type CareerKnowledgeSearch struct {
	Mode       string                           `json:"-"`
	Selections []CareerKnowledgeSearchSelection `json:"selections"`
	Query      string                           `json:"query"`
	TopK       int                              `json:"top_k"`
}
