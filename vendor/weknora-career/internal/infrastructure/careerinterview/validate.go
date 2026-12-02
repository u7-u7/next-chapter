// Package careerinterview validates private interview structure and exact textual
// evidence only. It does not establish model quality, ownership or send consent.
package careerinterview

import (
	"encoding/json"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
)

var ErrInput = errors.New("invalid private interview input")
var ErrOutput = errors.New("invalid private interview output")

// Prepared owns a copy of the exact selected input. A future service must bind
// it to private immutable source pins, membership and separately verified consent.
type Prepared struct {
	input types.CareerInterviewInput
	valid bool // Set only by successful Prepare; the exported zero value is inert.
}

func identifier(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func text(s string, max int, empty bool) bool { return types.InterviewTextValid(s, max, empty) }
func mode(s string) bool                      { return types.InterviewModeValid(s) }

func Prepare(input types.CareerInterviewInput) (*Prepared, error) {
	// Marshal's escaping counts toward the total limit; per-field rune limits alone
	// do not bound actual transmitted bytes. Validate originals before marshaling so
	// encoding/json cannot silently replace invalid UTF-8.
	if !mode(input.Mode) || input.SessionRevision < 1 || input.RubricVersion != types.CareerInterviewRubricVersion || input.Sources == nil || len(input.Sources) != 2 || input.Transcript == nil || len(input.Transcript) > 2*types.CareerInterviewMaxQuestions || len(input.Transcript)%2 != 0 || input.ExpectedNextSequence != len(input.Transcript)+1 {
		return nil, ErrInput
	}
	if input.Operation != types.CareerInterviewQuestionOperation && input.Operation != types.CareerInterviewFollowupOperation && input.Operation != types.CareerInterviewReviewOperation {
		return nil, ErrInput
	}
	pairs := len(input.Transcript) / 2
	if input.Operation != types.CareerInterviewReviewOperation && pairs >= types.CareerInterviewMaxQuestions {
		return nil, ErrInput
	}
	if input.Operation != types.CareerInterviewQuestionOperation && pairs == 0 {
		return nil, ErrInput
	}
	sourceIDs, kinds := map[string]bool{}, map[string]bool{}
	for _, s := range input.Sources {
		if !identifier(s.ID) || sourceIDs[s.ID] || (s.Kind != "resume" && s.Kind != "job") || kinds[s.Kind] || !text(s.Text, types.CareerInterviewMaxSourceRunes, false) {
			return nil, ErrInput
		}
		sourceIDs[s.ID] = true
		kinds[s.Kind] = true
	}
	ids := map[string]bool{}
	for i, m := range input.Transcript {
		if !identifier(m.ID) || ids[m.ID] || m.Sequence != i+1 {
			return nil, ErrInput
		}
		ids[m.ID] = true
		if i%2 == 0 {
			if m.Role != "assistant" || m.Kind != "question" || !text(m.Text, types.CareerInterviewMaxQuestionRunes, false) {
				return nil, ErrInput
			}
		} else {
			if m.Role != "user" || m.Kind != "answer" && m.Kind != "skipped" {
				return nil, ErrInput
			}
			if m.Kind == "skipped" && m.Text != "" || m.Kind == "answer" && !text(m.Text, types.CareerInterviewMaxAnswerRunes, false) {
				return nil, ErrInput
			}
		}
	}
	if input.Operation == types.CareerInterviewFollowupOperation && input.Transcript[len(input.Transcript)-1].Kind != "answer" {
		return nil, ErrInput
	}
	if !validMemoryContext(input) {
		return nil, ErrInput
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > types.CareerInterviewMaxInputBytes {
		return nil, ErrInput
	}
	var owned types.CareerInterviewInput
	if json.Unmarshal(raw, &owned) != nil {
		return nil, ErrInput
	}
	return &Prepared{input: owned, valid: true}, nil
}

// ModelInput returns a detached value; callers cannot mutate Prepared's evidence.
func (p *Prepared) ModelInput() types.CareerInterviewInput {
	if p == nil || !p.valid {
		return types.CareerInterviewInput{}
	}
	raw, _ := json.Marshal(p.input)
	var out types.CareerInterviewInput
	_ = json.Unmarshal(raw, &out)
	return out
}
func exactQuote(original string, start, end int, quote string) bool {
	if start < 0 || end <= start || !text(quote, types.CareerInterviewMaxQuoteRunes, false) {
		return false
	}
	runes := []rune(original)
	return end <= len(runes) && string(runes[start:end]) == quote
}
func (p *Prepared) sourceRefs(refs []types.CareerInterviewSourceReference) bool {
	if refs == nil || len(refs) > types.CareerInterviewMaxReferences {
		return false
	}
	for _, r := range refs {
		found := false
		for _, s := range p.input.Sources {
			if s.ID == r.SourceID {
				found = exactQuote(s.Text, r.Start, r.End, r.Quote)
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (p *Prepared) answerRefs(refs []types.CareerInterviewAnswerReference) bool {
	if refs == nil || len(refs) > types.CareerInterviewMaxReferences {
		return false
	}
	for _, r := range refs {
		found := false
		for _, m := range p.input.Transcript {
			if m.ID == r.AnswerID && m.Role == "user" && m.Kind == "answer" {
				found = exactQuote(m.Text, r.Start, r.End, r.Quote)
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (p *Prepared) ParseQuestion(raw []byte) (*types.CareerInterviewQuestionOutput, error) {
	if p == nil || !p.valid || (p.input.Operation != types.CareerInterviewQuestionOperation && p.input.Operation != types.CareerInterviewFollowupOperation) || !questionShape(raw) {
		return nil, ErrOutput
	}
	var value types.CareerInterviewQuestionOutput
	if strictDecode(raw, types.CareerInterviewMaxOutputBytes, &value) != nil || !text(value.Text, types.CareerInterviewMaxQuestionRunes, false) || !p.sourceRefs(value.SourceReferences) || !p.answerRefs(value.AnswerReferences) {
		return nil, ErrOutput
	}
	if p.input.Operation == types.CareerInterviewQuestionOperation && len(value.SourceReferences) == 0 {
		return nil, ErrOutput
	}
	if p.input.Operation == types.CareerInterviewFollowupOperation {
		last := p.input.Transcript[len(p.input.Transcript)-1].ID
		found := false
		for _, r := range value.AnswerReferences {
			if r.AnswerID == last {
				found = true
			}
		}
		if !found {
			return nil, ErrOutput
		}
	}
	return &value, nil
}
func (p *Prepared) ParseReview(raw []byte) (*types.CareerInterviewReviewOutput, error) {
	if p == nil || !p.valid || p.input.Operation != types.CareerInterviewReviewOperation || !reviewShape(raw) {
		return nil, ErrOutput
	}
	var value types.CareerInterviewReviewOutput
	if strictDecode(raw, types.CareerInterviewMaxOutputBytes, &value) != nil || value.RubricVersion != types.CareerInterviewRubricVersion || value.AssessmentKind != "model_subjective" || len(value.Dimensions) != 4 {
		return nil, ErrOutput
	}
	required := map[string]bool{"relevance": true, "reasoning": true, "evidence_specificity": true, "communication": true}
	for _, d := range value.Dimensions {
		if !required[d.ID] || !text(d.Assessment, types.CareerInterviewMaxNarrativeRunes, false) || !text(d.Improvement, types.CareerInterviewMaxNarrativeRunes, false) || !p.answerRefs(d.Evidence) {
			return nil, ErrOutput
		}
		delete(required, d.ID)
		switch d.Status {
		case "assessed":
			if d.Score == nil || *d.Score < 0 || *d.Score > 4 || len(d.Evidence) == 0 {
				return nil, ErrOutput
			}
		case "insufficient_evidence":
			if d.Score != nil || len(d.Evidence) != 0 {
				return nil, ErrOutput
			}
		default:
			return nil, ErrOutput
		}
	}
	return &value, nil
}
