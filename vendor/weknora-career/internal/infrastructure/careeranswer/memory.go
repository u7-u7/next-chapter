package careeranswer

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

// MemoryCandidate is a whole immutable catalog unit. The evidence ID and
// revision stay local. The provider receives only a preview-local ID and text.
type MemoryCandidate = types.CareerAnswerMemoryCandidate

// PrepareMemory checks the shape and content hashes of server-owned pins.
// Callers must separately enforce source authorization and model consent.
func PrepareMemory(question string, pins []MemoryCandidate) (*Prepared, error) {
	if !text(question, 1000) || pins == nil || len(pins) > MaxCandidates {
		return nil, ErrInput
	}
	in := Input{Version: Version, Question: question, Candidates: make([]Candidate, 0, len(pins))}
	evidence, memories := map[string]bool{}, map[string]bool{}
	for i, pin := range pins {
		b := pin.Basis
		if !idValid(pin.EvidenceID) || !idValid(b.MemoryID) || b.Revision < 2 ||
			evidence[pin.EvidenceID] || memories[b.MemoryID] || !text(pin.Text, 300) || hash(pin.Text) != b.ContentSHA256 {
			return nil, ErrInput
		}
		evidence[pin.EvidenceID], memories[b.MemoryID] = true, true
		in.Candidates = append(in.Candidates, Candidate{ID: fmt.Sprintf("c%d", i+1), Kind: "memory", End: utf8.RuneCountInString(pin.Text), Text: pin.Text})
	}
	raw, e := json.Marshal(in)
	if e != nil || len(raw) > MaxInputBytes {
		return nil, ErrInput
	}
	return &Prepared{input: in, memoryPins: append([]MemoryCandidate{}, pins...), valid: true}, nil
}
