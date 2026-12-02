package careerinterviewmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
)

// PayloadDigest hashes precisely the disclosed user-derived input, including
// mode, operation, session revision, sequence, source text and transcript.
// It is NOT proof of live source access; the persisted send fence must recheck
// immutable source pins and live membership separately.
func PayloadDigest(p *careerinterview.Prepared) (string, error) {
	raw, err := payload(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func payload(p *careerinterview.Prepared) ([]byte, error) {
	if p == nil {
		return nil, InvalidInput
	}
	input := p.ModelInput()
	// Revalidation rejects the exported Prepared zero value and future invalid
	// states, not just nil. Input returns an owned copy.
	if _, err := careerinterview.Prepare(input); err != nil {
		return nil, InvalidInput
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > types.CareerInterviewMaxInputBytes {
		return nil, InvalidInput
	}
	return raw, nil
}
