package careerrewrite

import (
	"encoding/json"
	"regexp"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
)

type edit struct {
	BlockID       string                            `json:"block_id"`
	ClaimID       string                            `json:"claim_id"`
	ProposedText  string                            `json:"proposed_text"`
	EvidenceLinks []types.CareerRewriteEvidenceLink `json:"evidence_links"`
	Reason        string                            `json:"reason,omitempty"`
}
type output struct {
	Edits []edit `json:"edits"`
}
type Proposal struct {
	prepared  *Prepared
	validated output
}

func (Proposal) String() string               { return "private rewrite proposal [redacted]" }
func (Proposal) GoString() string             { return "private rewrite proposal [redacted]" }
func (Proposal) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type Preview struct {
	Suggestions    []types.CareerRewriteSuggestion
	RenderedBlocks []types.CareerApprovedTextBlock
	RenderedDigest string
	CanApprove     bool
}

func (p *Prepared) Parse(raw []byte) (*Proposal, error) {
	if p == nil || !p.valid {
		return nil, ErrInvalid
	}
	if len(raw) > MaxOutputBytes {
		return nil, ErrLimit
	}
	var out output
	if careerjson.Decode(raw, MaxOutputBytes, &out) != nil {
		return nil, ErrInvalid
	}
	canonical, e := json.Marshal(out)
	if e != nil || !exactShape(raw, canonical) || out.Edits == nil || len(out.Edits) != len(p.targets) {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	size := 0
	for _, change := range out.Edits {
		if p.input.IncludeRewriteReason {
			if !types.InterviewTextValid(change.Reason, MaxReasonRunes, false) {
				return nil, ErrInvalid
			}
		} else if change.Reason != "" {
			return nil, ErrInvalid
		}
		if utf8.RuneCountInString(change.ProposedText) > MaxTextRunes {
			return nil, ErrLimit
		}
		target, ok := p.targets[change.ClaimID]
		if !ok || seen[change.ClaimID] || change.BlockID != target.BlockID || !text(change.ProposedText) || !sameProtectedLiterals(target.BeforeText, change.ProposedText) {
			return nil, ErrInvalid
		}
		size += len(change.ProposedText)
		if size > MaxProposedBytes {
			return nil, ErrLimit
		}
		seen[change.ClaimID] = true
		if !validLinks(change, p.units[change.BlockID]) {
			return nil, ErrInvalid
		}
	}
	// Canonical order follows the prepared target roster, not model array order.
	byID := map[string]edit{}
	for _, change := range out.Edits {
		byID[change.ClaimID] = change
	}
	ordered := output{Edits: []edit{}}
	for _, target := range p.input.Targets {
		ordered.Edits = append(ordered.Edits, byID[target.ClaimID])
	}
	proposal := &Proposal{prepared: p, validated: clone(ordered)}
	presentation, e := json.Marshal(proposal.Suggestions())
	if e != nil {
		return nil, ErrInvalid
	}
	if len(presentation) > 1<<20 {
		return nil, ErrLimit
	}
	return proposal, nil
}

// These lexical checks preserve exact spellings and multiplicities, not meaning.
// Numeric tokens are maximal ASCII digit runs; spelling numbers in Chinese (or
// changing their notation) is deliberately unsupported by this narrow boundary.
var numberLiteral = regexp.MustCompile(`[0-9]+`)
var emailLiteral = regexp.MustCompile("[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+(?:\\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+)*@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+")

func sameProtectedLiterals(before, proposed string) bool {
	for _, pattern := range []*regexp.Regexp{numberLiteral, emailLiteral} {
		counts := map[string]int{}
		for _, token := range pattern.FindAllString(before, -1) {
			counts[token]++
		}
		for _, token := range pattern.FindAllString(proposed, -1) {
			counts[token]--
		}
		for _, count := range counts {
			if count != 0 {
				return false
			}
		}
	}
	return true
}

func validLinks(change edit, units map[string]types.CareerRewriteSourceUnit) bool {
	proposed := []rune(change.ProposedText)
	covered := make([]bool, len(proposed))
	last := 0
	if change.EvidenceLinks == nil || len(change.EvidenceLinks) < 1 || len(change.EvidenceLinks) > 64 {
		return false
	}
	for _, link := range change.EvidenceLinks {
		if link.Start < last || link.End <= link.Start || link.End > len(proposed) || link.References == nil || len(link.References) < 1 || len(link.References) > 10 {
			return false
		}
		last = link.End
		seen := map[types.CareerRewriteReference]bool{}
		for _, ref := range link.References {
			unit, ok := units[ref.UnitID]
			source := []rune(unit.Text)
			if !ok || ref.Start < 0 || ref.End <= ref.Start || ref.End > len(source) || !types.InterviewTextValid(ref.Quote, MaxTextRunes, false) || string(source[ref.Start:ref.End]) != ref.Quote || seen[ref] {
				return false
			}
			seen[ref] = true
		}
		for i := link.Start; i < link.End; i++ {
			covered[i] = true
		}
	}
	for i, r := range proposed {
		if !unicode.IsSpace(r) && !covered[i] {
			return false
		}
	}
	return true
}
func exactShape(raw, canonical []byte) bool {
	var a, b any
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(canonical, &b) != nil {
		return false
	}
	var equal func(any, any) bool
	equal = func(a, b any) bool {
		if a == nil || b == nil {
			return false
		}
		switch y := b.(type) {
		case map[string]any:
			x, ok := a.(map[string]any)
			if !ok || len(x) != len(y) {
				return false
			}
			for k, z := range y {
				v, ok := x[k]
				if !ok || !equal(v, z) {
					return false
				}
			}
			return true
		case []any:
			x, ok := a.([]any)
			if !ok || len(x) != len(y) {
				return false
			}
			for i, z := range y {
				if !equal(x[i], z) {
					return false
				}
			}
			return true
		default:
			return true
		}
	}
	return equal(a, b)
}
func (p *Proposal) ValidatedJSON() []byte {
	if p == nil || p.prepared == nil || !p.prepared.valid {
		return nil
	}
	raw, _ := json.Marshal(p.validated)
	return raw
}
func (p *Proposal) Suggestions() []types.CareerRewriteSuggestion {
	if p == nil || p.prepared == nil || !p.prepared.valid {
		return nil
	}
	out := []types.CareerRewriteSuggestion{}
	for _, change := range p.validated.Edits {
		target := p.prepared.targets[change.ClaimID]
		units := []types.CareerRewriteSourceUnit{}
		referenced := map[string]bool{}
		for _, link := range change.EvidenceLinks {
			for _, ref := range link.References {
				referenced[ref.UnitID] = true
			}
		}
		for _, block := range p.prepared.input.Blocks {
			if block.ID == change.BlockID {
				for _, unit := range block.SourceUnits {
					if referenced[unit.ID] {
						units = append(units, clone(unit))
					}
				}
			}
		}

		out = append(out, types.CareerRewriteSuggestion{BlockID: change.BlockID, ClaimID: change.ClaimID, BeforeText: target.BeforeText, BeforeSHA256: target.BeforeSHA256, ProposedText: change.ProposedText, EvidenceLinks: clone(change.EvidenceLinks), SourceUnits: units, Status: "pending", SemanticSupport: "not_verified", Reason: change.Reason})
	}
	return out
}
func (p *Proposal) Preview(decisions []types.CareerProposalDecision) (*Preview, error) {
	if p == nil || p.prepared == nil || !p.prepared.valid || len(decisions) != len(p.validated.Edits) {
		return nil, ErrInvalid
	}
	states := map[string]string{}
	for _, decision := range decisions {
		target, ok := p.prepared.targets[decision.ClaimID]
		if !ok || target.BlockID != decision.BlockID || states[decision.ClaimID] != "" || (decision.Status != "pending" && decision.Status != "accepted" && decision.Status != "rejected") {
			return nil, ErrInvalid
		}
		states[decision.ClaimID] = decision.Status
	}
	out := &Preview{Suggestions: p.Suggestions(), RenderedBlocks: clone(p.prepared.baseline), CanApprove: true}
	for i := range out.Suggestions {
		suggestion := &out.Suggestions[i]
		suggestion.Status = states[suggestion.ClaimID]
		if suggestion.Status == "pending" {
			out.CanApprove = false
		}
		if suggestion.Status != "accepted" {
			continue
		}
		for j := range out.RenderedBlocks {
			block := &out.RenderedBlocks[j]
			if block.ID != suggestion.BlockID {
				continue
			}
			for k := range block.Members {
				if block.Members[k].ClaimID == suggestion.ClaimID {
					block.Members[k].Text = suggestion.ProposedText
					block.Members[k].Origin = "user_accepted_model"
				}
			}
		}
	}
	for _, block := range p.prepared.groups {
		for _, member := range block.Members {
			if member.Status != "confirmed" {
				out.CanApprove = false
			}
		}
	}
	document := p.document(out.RenderedBlocks)
	raw, e := json.Marshal(document)
	if e != nil {
		return nil, ErrInvalid
	}
	if len(raw) > 1<<20 {
		return nil, ErrLimit
	}
	out.RenderedDigest = digest(raw)
	return out, nil
}
func (p *Proposal) document(blocks []types.CareerApprovedTextBlock) *types.CareerApprovedRewriteDocument {
	return &types.CareerApprovedRewriteDocument{SchemaVersion: DocumentSchemaVersion, BaseApprovedID: clone(p.prepared.input.BaseApprovedID), Blocks: clone(blocks)}
}
func (p *Proposal) BuildApprovedDocument(decisions []types.CareerProposalDecision) (*types.CareerApprovedRewriteDocument, error) {
	view, e := p.Preview(decisions)
	if e != nil {
		return nil, e
	}
	if !view.CanApprove {
		return nil, ErrInvalid
	}
	return p.document(view.RenderedBlocks), nil
}
