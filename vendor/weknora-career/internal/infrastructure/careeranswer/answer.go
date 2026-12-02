// Package careeranswer validates private retrieved evidence and answer citations.
// Exact textual references do not establish semantic support, ownership or consent.
package careeranswer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const (
	Version        = "private-cited-answer-v1"
	MaxCandidates  = 10
	MaxInputBytes  = 64 * 1024
	MaxOutputBytes = 32 * 1024
)

var ErrInput = errors.New("invalid private answer evidence")
var ErrOutput = errors.New("invalid private cited answer")

// Candidate IDs are local to this exact preview, never source access handles.
type Candidate struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}
type Input struct {
	Version    string      `json:"version"`
	Question   string      `json:"question"`
	Candidates []Candidate `json:"candidates"`
}
type Citation struct {
	CandidateID string `json:"candidate_id"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Quote       string `json:"quote"`
}
type Claim struct {
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
}
type Answer struct {
	Status string  `json:"status"`
	Claims []Claim `json:"claims"`
}

// Prepared owns the complete server-derived retrieval pins as well as the exact
// model input. It cannot be constructed effectively from a public JSON request.
type Prepared struct {
	input      Input
	hits       []types.CareerNativeIndexHit
	memoryPins []MemoryCandidate
	valid      bool
}

func (Prepared) String() string   { return "private answer evidence [redacted]" }
func (Prepared) GoString() string { return "private answer evidence [redacted]" }

func text(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}
func hash(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func hashValid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == sha256.Size && strings.ToLower(s) == s
}
func idValid(s string) bool {
	id, e := uuid.Parse(s)
	return e == nil && id != uuid.Nil && id.String() == s
}

// ValidBasis checks provenance shape only, not full source bytes or ownership.
func ValidBasis(b types.CareerStructureBasis) bool {
	if !idValid(b.DocumentID) || !idValid(b.VersionID) || !hashValid(b.SourceSHA256) || !hashValid(b.TextSHA256) || b.SchemaVersion != types.CareerStructureSchemaVersion || b.RulesetVersion != types.CareerStructureRulesetVersion {
		return false
	}
	extracted := b.DocumentKind == types.CareerResume && b.SourceProvenance == "extracted_resume" || b.DocumentKind == types.CareerJob && b.SourceProvenance == "extracted_job"
	if extracted {
		return b.ExtractionRunID != nil && idValid(*b.ExtractionRunID) && b.ParserVersion != nil && text(*b.ParserVersion, 128)
	}
	return b.DocumentKind == types.CareerJob && b.SourceProvenance == "provided_job_text" && b.ExtractionRunID == nil && b.ParserVersion == nil && b.SourceSHA256 == b.TextSHA256
}
func validHit(h types.CareerNativeIndexHit) bool {
	e := h.Evidence
	return idValid(h.PolicyID) && h.Generation == 1 && ValidBasis(h.Source) && !math.IsNaN(h.Score) && !math.IsInf(h.Score, 0) && e.Start >= 0 && e.End > e.Start && text(e.Quote, 512) && utf8.RuneCountInString(e.Quote) == e.End-e.Start && hash(e.Quote) == e.QuoteSHA256
}

// Prepare accepts only revalidated hits from the trusted retrieval service. It
// proves self-consistency, not live authority; every send/read still needs ACL.
// Overflow fails instead of silently shortening the disclosed selected evidence.
func Prepare(question string, hits []types.CareerNativeIndexHit) (*Prepared, error) {
	if !text(question, 1000) || hits == nil || len(hits) > MaxCandidates {
		return nil, ErrInput
	}
	input := Input{Version: Version, Question: question, Candidates: make([]Candidate, 0, len(hits))}
	seen := map[string]bool{}
	bases := map[string]string{}
	for i, h := range hits {
		if !validHit(h) {
			return nil, ErrInput
		}
		basis, _ := json.Marshal(h.Source)
		if previous, ok := bases[h.PolicyID]; ok && previous != string(basis) {
			return nil, ErrInput
		}
		bases[h.PolicyID] = string(basis)
		identity := fmt.Sprintf("%s/%d/%d", h.PolicyID, h.Evidence.Start, h.Evidence.End)
		if seen[identity] {
			return nil, ErrInput
		}
		seen[identity] = true
		input.Candidates = append(input.Candidates, Candidate{ID: fmt.Sprintf("c%d", i+1), Kind: h.Source.DocumentKind, Start: h.Evidence.Start, End: h.Evidence.End, Text: h.Evidence.Quote})
	}
	raw, e := json.Marshal(input)
	if e != nil || len(raw) > MaxInputBytes {
		return nil, ErrInput
	}
	// Copy nested provenance/locator pointers too; retrieved values are mutable.
	raw, e = json.Marshal(hits)
	if e != nil || len(raw) > 256*1024 {
		return nil, ErrInput
	}
	var owned []types.CareerNativeIndexHit
	if json.Unmarshal(raw, &owned) != nil {
		return nil, ErrInput
	}
	return &Prepared{input: input, hits: owned, valid: true}, nil
}
func (p *Prepared) ModelInput() Input {
	if p == nil || !p.valid {
		return Input{}
	}
	out := p.input
	out.Candidates = append([]Candidate{}, p.input.Candidates...)
	return out
}

// EvidenceDigest binds complete private provenance, which is deliberately not
// sent to the provider. Equal snippets from different versions are not consent.
func (p *Prepared) EvidenceDigest() (string, error) {
	if p == nil || !p.valid {
		return "", ErrInput
	}
	var raw []byte
	var e error
	if p.memoryPins != nil {
		raw, e = json.Marshal(struct {
			Family string            `json:"family"`
			Pins   []MemoryCandidate `json:"pins"`
		}{"confirmed_memory", p.memoryPins})
	} else {
		raw, e = json.Marshal(p.hits)
	}
	if e != nil {
		return "", ErrInput
	}
	return hash(string(raw)), nil
}

// Hit resolves a model-local reference to a detached server pin. Do not reuse
// whole-hit locators for a smaller quote: rebuild its exact original location.
func (p *Prepared) Hit(candidateID string) (*types.CareerNativeIndexHit, error) {
	if p == nil || !p.valid {
		return nil, ErrInput
	}
	for i, c := range p.input.Candidates {
		if c.ID == candidateID {
			raw, _ := json.Marshal(p.hits[i])
			var out types.CareerNativeIndexHit
			if json.Unmarshal(raw, &out) == nil {
				return &out, nil
			}
			break
		}
	}
	return nil, ErrInput
}
func (p *Prepared) citationValid(c Citation) bool {
	for _, candidate := range p.input.Candidates {
		if candidate.ID != c.CandidateID {
			continue
		}
		if c.Start < candidate.Start || c.End <= c.Start || c.End > candidate.End || !text(c.Quote, 512) {
			return false
		}
		runes := []rune(candidate.Text)
		return string(runes[c.Start-candidate.Start:c.End-candidate.Start]) == c.Quote
	}
	return false
}

// Parse accepts only complete JSON. It never repairs prose, fills missing
// citations, normalizes quotes or converts malformed output into a refusal.
func (p *Prepared) Parse(raw []byte) (*Answer, error) {
	if p == nil || !p.valid {
		return nil, ErrOutput
	}
	var a Answer
	if careerjson.Decode(raw, MaxOutputBytes, &a) != nil || !answerShape(raw) || a.Claims == nil || len(a.Claims) > 8 {
		return nil, ErrOutput
	}
	if a.Status == "insufficient_evidence" && len(a.Claims) == 0 {
		return &a, nil
	}
	if a.Status != "answered" || len(a.Claims) == 0 || len(p.input.Candidates) == 0 {
		return nil, ErrOutput
	}
	for _, claim := range a.Claims {
		if !text(claim.Text, 1000) || claim.Citations == nil || len(claim.Citations) < 1 || len(claim.Citations) > 5 {
			return nil, ErrOutput
		}
		seen := map[Citation]bool{}
		for _, c := range claim.Citations {
			if seen[c] || !p.citationValid(c) {
				return nil, ErrOutput
			}
			seen[c] = true
		}
	}
	return &a, nil
}

// NoEvidence is local and does not need a supplier request or invented answer.
func (p *Prepared) NoEvidence() (*Answer, bool) {
	if p == nil || !p.valid || len(p.input.Candidates) != 0 {
		return nil, false
	}
	return &Answer{Status: "insufficient_evidence", Claims: []Claim{}}, true
}
