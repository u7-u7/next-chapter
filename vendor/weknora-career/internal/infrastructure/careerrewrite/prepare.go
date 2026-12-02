// Package careerrewrite validates proposed wording and exact citation mechanics.
// It never verifies semantic equivalence, facts, access or provider consent.
package careerrewrite

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const MaxInputBytes = 256 << 10
const MaxOutputBytes = 64 << 10
const MaxProposedBytes = 32 << 10
const MaxTextRunes = 4000
const MaxReasonRunes = 600
const DocumentSchemaVersion = "career-approved-rewrite-document/v1"

var ErrInvalid = errors.New("invalid private wording proposal")
var ErrLimit = errors.New("private wording capacity exceeded")

type ModelMember struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Field        string `json:"field"`
	OriginalText string `json:"original_text"`
	BeforeText   string `json:"before_text"`
	Origin       string `json:"origin"`
}
type ModelBlock struct {
	ID          string                          `json:"id"`
	Kind        string                          `json:"kind"`
	Members     []ModelMember                   `json:"members"`
	SourceUnits []types.CareerRewriteSourceUnit `json:"source_units"`
}
type Target struct {
	BlockID      string `json:"block_id"`
	ClaimID      string `json:"claim_id"`
	BeforeText   string `json:"before_text"`
	BeforeSHA256 string `json:"before_sha256"`
}
type ModelInput struct {
	SchemaVersion        string                      `json:"schema_version"`
	ResumeID             string                      `json:"resume_id"`
	ResumeRevision       int                         `json:"resume_revision"`
	JobID                string                      `json:"job_id"`
	JobRevision          int                         `json:"job_revision"`
	BaseApprovedID       *string                     `json:"base_approved_id,omitempty"`
	Blocks               []ModelBlock                `json:"blocks"`
	Targets              []Target                    `json:"targets"`
	Requirements         []careercompose.Requirement `json:"requirements"`
	IncludeRewriteReason bool                        `json:"include_rewrite_reason,omitempty"`
}
type Prepared struct {
	input    ModelInput
	groups   []careercompose.Group
	order    []string
	baseline []types.CareerApprovedTextBlock
	targets  map[string]Target
	units    map[string]map[string]types.CareerRewriteSourceUnit
	valid    bool
}

func (Prepared) String() string     { return "private rewrite prepared [redacted]" }
func (Prepared) GoString() string   { return "private rewrite prepared [redacted]" }
func (ModelInput) String() string   { return "private rewrite input [redacted]" }
func (ModelInput) GoString() string { return "private rewrite input [redacted]" }
func id(s string) bool              { v, e := uuid.Parse(s); return e == nil && v != uuid.Nil && v.String() == s }
func digest(raw []byte) string      { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func clone[T any](v T) T {
	raw, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}
func narrative(c types.CareerStructureClaim) bool {
	if c.Field != "statement" && c.Field != "description" {
		return false
	}
	switch c.Kind {
	case "education", "experience", "project", "skill", "unclassified":
		return true
	}
	return false
}
func text(s string) bool { return types.InterviewTextValid(s, MaxTextRunes, false) }
func (p *Prepared) ModelInput() ModelInput {
	if p == nil || !p.valid {
		return ModelInput{}
	}
	return clone(p.input)
}
func (p *Prepared) Groups() []careercompose.Group {
	if p == nil || !p.valid {
		return nil
	}
	return clone(p.groups)
}
func (p *Prepared) BlockOrder() []string {
	if p == nil || !p.valid {
		return nil
	}
	return append([]string(nil), p.order...)
}
func (p *Prepared) PayloadDigest() (string, error) {
	if p == nil || !p.valid {
		return "", ErrInvalid
	}
	raw, e := json.Marshal(p.input)
	if e != nil {
		return "", ErrInvalid
	}
	if len(raw) > MaxInputBytes {
		return "", ErrLimit
	}
	return digest(raw), nil
}

// Prepare receives already owned immutable sources. Current source versions,
// composition/boundary revisions and the approved base's owner are repo gates.
func Prepare(resume, job *types.CareerStructure, boundary *types.CareerCompositionBoundaryReview, source *types.CareerStructureSource, targets []string, base *types.CareerApprovedPreview, includeReason ...bool) (*Prepared, error) {
	if len(includeReason) > 1 {
		return nil, ErrInvalid
	}
	if len(targets) > 20 {
		return nil, ErrLimit
	}
	if boundary == nil || source == nil || resume == nil || len(targets) < 1 {
		return nil, ErrInvalid
	}
	if len(source.Text) > 1<<20 {
		return nil, ErrLimit
	}
	if !reflect.DeepEqual(source.Basis, resume.Basis) || !utf8.ValidString(source.Text) || len(source.Text) == 0 || digest([]byte(source.Text)) != resume.Basis.TextSHA256 {
		return nil, ErrInvalid
	}
	blocks := make([]careercompose.ConfirmedBlock, 0, len(boundary.Blocks))
	confirmed := map[string]bool{}
	for _, b := range boundary.Blocks {
		blocks = append(blocks, careercompose.ConfirmedBlock{ID: b.ID, GroupIDs: append([]string(nil), b.GroupIDs...), Confirmed: b.Confirmed, Movable: b.Movable})
		confirmed[b.ID] = b.Confirmed
	}
	review := careercompose.BoundaryReview{ResumeID: boundary.ResumeID, ResumeRevision: boundary.ResumeRevision, ResumeBasis: boundary.ResumeBasis, JobID: boundary.JobID, JobRevision: boundary.JobRevision, JobBasis: boundary.JobBasis, Blocks: blocks}
	prepared, e := careercompose.PrepareReviewedBlocks(resume, job, review)
	if e != nil {
		return nil, ErrInvalid
	}
	p := &Prepared{groups: prepared.Groups(), targets: map[string]Target{}, units: map[string]map[string]types.CareerRewriteSourceUnit{}}
	if e = p.setBaseline(resume, job, base); e != nil {
		return nil, e
	}
	selected := map[string]bool{}
	for _, target := range targets {
		if !id(target) || selected[target] {
			return nil, ErrInvalid
		}
		selected[target] = true
	}
	input := ModelInput{SchemaVersion: "career-text-rewrite-input/v1", ResumeID: resume.ID, ResumeRevision: resume.Revision, JobID: job.ID, JobRevision: job.Revision, Blocks: []ModelBlock{}, Targets: []Target{}, Requirements: []careercompose.Requirement{}}
	if len(includeReason) == 1 && includeReason[0] {
		input.IncludeRewriteReason = true
		input.SchemaVersion = "career-text-rewrite-input/v2"
	}
	if base != nil {
		v := base.Version.ID
		input.BaseApprovedID = &v
	}
	baseline := map[string]types.CareerApprovedTextMember{}
	for _, b := range p.baseline {
		for _, m := range b.Members {
			baseline[m.ClaimID] = m
		}
	}
	rawRunes := []rune(source.Text)
	for _, group := range p.groups {
		chosen := false
		for _, claim := range group.Members {
			chosen = chosen || selected[claim.ID]
		}
		if !chosen {
			continue
		}
		if !confirmed[group.ID] {
			return nil, ErrInvalid
		}
		block := ModelBlock{ID: group.ID, Kind: group.Kind, Members: []ModelMember{}, SourceUnits: []types.CareerRewriteSourceUnit{}}
		for _, claim := range group.Members {
			if claim.Status != "confirmed" {
				return nil, ErrInvalid
			}
			before := baseline[claim.ID]
			block.Members = append(block.Members, ModelMember{ID: claim.ID, Kind: claim.Kind, Field: claim.Field, OriginalText: claim.Value, BeforeText: before.Text, Origin: before.Origin})
			units, e := sourceUnits(group.ID, claim, before, rawRunes)
			if e != nil {
				return nil, e
			}
			block.SourceUnits = append(block.SourceUnits, units...)
			if selected[claim.ID] {
				if !narrative(claim) {
					return nil, ErrInvalid
				}
				target := Target{BlockID: group.ID, ClaimID: claim.ID, BeforeText: before.Text, BeforeSHA256: digest([]byte(before.Text))}
				p.targets[claim.ID] = target
				input.Targets = append(input.Targets, target)
			}
		}
		p.units[group.ID] = map[string]types.CareerRewriteSourceUnit{}
		for _, unit := range block.SourceUnits {
			p.units[group.ID][unit.ID] = unit
		}
		input.Blocks = append(input.Blocks, block)
	}
	if len(p.targets) != len(selected) {
		return nil, ErrInvalid
	}
	for _, claim := range job.Claims {
		if claim.Status == "confirmed" && claim.Kind == "jd_requirement" {
			input.Requirements = append(input.Requirements, careercompose.Requirement{ID: claim.ID, Value: claim.Value, Origin: claim.Origin})
		}
	}
	p.input = clone(input)
	raw, e := json.Marshal(p.input)
	if e != nil {
		return nil, ErrInvalid
	}
	if len(raw) > MaxInputBytes {
		return nil, ErrLimit
	}
	p.valid = true
	return p, nil
}
func sourceUnits(block string, claim types.CareerStructureClaim, before types.CareerApprovedTextMember, source []rune) ([]types.CareerRewriteSourceUnit, error) {
	units := []types.CareerRewriteSourceUnit{}
	add := func(kind, value string, evidence *types.CareerStructureEvidence) {
		identity, _ := json.Marshal(struct {
			Block, Claim, Kind, Text string
			Evidence                 *types.CareerStructureEvidence
		}{block, claim.ID, kind, value, evidence})
		units = append(units, types.CareerRewriteSourceUnit{ID: "u-" + digest(identity), Kind: kind, ClaimID: claim.ID, Text: value, OriginalEvidence: clone(evidence)})
	}
	if !text(claim.Value) {
		return nil, ErrInvalid
	}
	add("user_confirmed_text", claim.Value, nil)
	for _, evidence := range claim.Evidence {
		if evidence.Start < 0 || evidence.End <= evidence.Start || evidence.End > len(source) || !text(evidence.Quote) || string(source[evidence.Start:evidence.End]) != evidence.Quote || digest([]byte(evidence.Quote)) != evidence.QuoteSHA256 {
			return nil, ErrInvalid
		}
		value := evidence
		add("original_quote", evidence.Quote, &value)
	}
	if before.Origin == "user_accepted_model" {
		if !text(before.Text) {
			return nil, ErrInvalid
		}
		add("user_approved_rewrite", before.Text, nil)
	}
	return units, nil
}
