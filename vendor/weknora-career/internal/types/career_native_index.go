package types

import "errors"

var ErrCareerNativeIndexUnavailable = errors.New("private native index unavailable")

// These are publication limits, not upload/parser limits. No partial source is
// indexed on overflow; the original remains available in private staging.
const (
	CareerNativeIndexMaxSourceBytes = CareerStructureMaxSnapshotBytes
	CareerNativeIndexMaxChunks      = 50000
	CareerNativeIndexMaxCorpusBytes = 100 * 1024 * 1024
	CareerNativeIndexMaxCorpora     = 1000
)

// Internal service command: original text, owner, hashes and SQL identifiers
// are always resolved by the repository, never supplied by an HTTP client.
type CareerNativeIndexPublish struct {
	PolicyID        string
	Generation      int64
	ExplicitConfirm bool
}

type CareerNativeIndexPublication struct {
	PolicyID   string `json:"policy_id"`
	Generation int64  `json:"generation"`
	ChunkCount int    `json:"chunk_count"`
	Replayed   bool   `json:"replayed"`
}

type CareerNativeIndexSearch struct {
	Mode       string
	Selections []CareerNativeSourceSelection
	Query      string
	TopK       int
}

type CareerNativeIndexHit struct {
	PolicyID   string                  `json:"policy_id"`
	Generation int64                   `json:"generation"`
	Source     CareerStructureBasis    `json:"source"`
	Evidence   CareerStructureEvidence `json:"evidence"`
	Score      float64                 `json:"score"`
}

func (CareerNativeIndexHit) String() string   { return "private native index hit [redacted]" }
func (CareerNativeIndexHit) GoString() string { return "private native index hit [redacted]" }

// Only opaque identity and lease token cross the internal worker boundary.
// The repository re-reads all physical identities from the durable outbox.
type CareerNativeIndexCleanupLease struct {
	CorpusID string `json:"-"`
	Token    string `json:"-"`
}

func (CareerNativeIndexCleanupLease) String() string { return "private index cleanup lease [redacted]" }
func (CareerNativeIndexCleanupLease) GoString() string {
	return "private index cleanup lease [redacted]"
}
