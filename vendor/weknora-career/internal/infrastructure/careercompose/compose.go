// Package careercompose rearranges complete, pinned, explicitly reviewed groups.
// It performs no model calls, authorization, fact verification or semantic rewrite.
// Callers must revalidate current ownership/membership and pins before saving.
package careercompose

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const MaxOutputBytes = 65536

var ErrInvalid = errors.New("invalid composition suggestion")
var ErrLayout = errors.New("non-contiguous source group")
var ErrNoEligible = errors.New("no eligible confirmed composition material")

type Group struct {
	ID       string                       `json:"id"`
	Kind     string                       `json:"kind"`
	Members  []types.CareerStructureClaim `json:"members"`
	Eligible bool                         `json:"eligible"`
}
type Requirement struct {
	ID     string `json:"id"`
	Value  string `json:"value"`
	Origin string `json:"origin"`
}

// ModelMember omits evidence quotes, locators, diagnostics and unrelated identity
// fields. Value is untrusted input and must remain text, never instructions.
type ModelMember struct {
	ID     string `json:"id"`
	Field  string `json:"field"`
	Value  string `json:"value"`
	Origin string `json:"origin"`
}
type ModelGroup struct {
	ID      string        `json:"id"`
	Kind    string        `json:"kind"`
	Members []ModelMember `json:"members"`
}
type ModelInput struct {
	Groups       []ModelGroup  `json:"groups"`
	Requirements []Requirement `json:"requirements"`
}
type Prepared struct {
	resume       *types.CareerStructure
	job          *types.CareerStructure
	groups       []Group
	eligible     map[string]bool
	requirements map[string]bool
}
type Link struct {
	GroupID        string   `json:"group_id"`
	RequirementIDs []string `json:"requirement_ids"`
}
type modelOutput struct {
	GroupOrder       []string `json:"group_order"`
	RequirementLinks []Link   `json:"requirement_links"`
}
type Suggestion struct {
	GroupID        string   `json:"group_id"`
	OriginalIndex  int      `json:"original_index"`
	SuggestedRank  int      `json:"suggested_rank"`
	RequirementIDs []string `json:"requirement_ids"`
	Status         string   `json:"status"`
}
type Proposal struct {
	ResumeID       string       `json:"resume_id"`
	ResumeRevision int          `json:"resume_revision"`
	JobID          string       `json:"job_id"`
	JobRevision    int          `json:"job_revision"`
	Suggestions    []Suggestion `json:"suggestions"`
	order          []string
	prepared       *Prepared
	validated      modelOutput
}
type Decision struct {
	GroupID string `json:"group_id"`
	Status  string `json:"status"`
}
type Move struct {
	GroupID string `json:"group_id"`
	Before  int    `json:"before"`
	After   int    `json:"after"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
}
type Preview struct {
	Groups       []Group  `json:"groups"`
	BeforeOrder  []string `json:"before_order"`
	AfterOrder   []string `json:"after_order"`
	Diff         []Move   `json:"diff"`
	PendingCount int      `json:"pending_count"`
	CanConfirm   bool     `json:"can_confirm"`
}

func id(s string) bool       { u, e := uuid.Parse(s); return e == nil && u != uuid.Nil && u.String() == s }
func clone[T any](v T) T     { b, _ := json.Marshal(v); var out T; _ = json.Unmarshal(b, &out); return out }
func safeText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }
func allStringsValid(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return safeText(v.String())
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			return allStringsValid(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !allStringsValid(v.Field(i)) {
				return false
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if !allStringsValid(v.Index(i)) {
				return false
			}
		}
	}
	return true
}
func validStructure(s *types.CareerStructure, kind string) bool {
	if s == nil || !allStringsValid(reflect.ValueOf(s)) || !id(s.ID) || s.Revision < 1 || s.Revision > 50 || s.Basis.DocumentKind != kind || s.Basis.SchemaVersion != types.CareerStructureSchemaVersion || s.Basis.RulesetVersion != types.CareerStructureRulesetVersion || len(s.Claims) > types.CareerStructureMaxClaims {
		return false
	}
	encoded, err := json.Marshal(s)
	if err != nil || len(encoded) > types.CareerStructureMaxSnapshotBytes {
		return false
	}
	seen := map[string]bool{}
	for _, c := range s.Claims {
		if !id(c.ID) || !id(c.GroupID) || seen[c.ID] || !safeText(c.Value) || utf8.RuneCountInString(c.Value) > types.CareerStructureMaxValueRunes || !safeText(c.Field) || (c.Status != "confirmed" && c.Status != "proposed" && c.Status != "rejected") || (c.Origin != "manual" && c.Origin != "source_literal") {
			return false
		}
		seen[c.ID] = true
	}
	return true
}

// BoundaryReview records an explicit human decision that each block includes
// its complete contextual attribution. Claim confirmation alone cannot create it.
// The application must authenticate the reviewer and persist this exact binding;
// this pure engine neither authenticates the supplied assertion nor verifies facts.
type BoundaryReview struct {
	ResumeID       string                     `json:"resume_id"`
	ResumeRevision int                        `json:"resume_revision"`
	ResumeBasis    types.CareerStructureBasis `json:"resume_basis"`
	JobID          string                     `json:"job_id"`
	JobRevision    int                        `json:"job_revision"`
	JobBasis       types.CareerStructureBasis `json:"job_basis"`
	Blocks         []ConfirmedBlock           `json:"blocks"`
}
type ConfirmedBlock struct {
	ID        string   `json:"id"`
	GroupIDs  []string `json:"group_ids"`
	Confirmed bool     `json:"confirmed"`
	Movable   bool     `json:"movable"`
}

// Prepare deliberately fails closed. Automatically generated group boundaries
// are not complete employment/project entities and must never be movable alone.
func Prepare(resume, job *types.CareerStructure) (*Prepared, error) {
	return nil, ErrNoEligible
}

// Movability is an explicit layout decision, not permission to transmit data.
// Personal text can occur in any field; the caller still needs provider consent
// and input minimization. Unknown identity/contact fields fail closed here.
func movableField(kind, field string) bool {
	allowed := map[string][]string{
		"education":    {"statement", "institution", "degree", "major", "description"},
		"experience":   {"statement", "organization", "role", "description"},
		"project":      {"statement", "name", "organization", "role", "description"},
		"skill":        {"statement", "skill_name", "description"},
		"unclassified": {"statement", "description"},
	}
	for _, f := range allowed[kind] {
		if f == field {
			return true
		}
	}
	return false
}

// ValidateBoundary checks a saveable complete boundary partition, including an
// all-locked review. It grants neither model eligibility nor transmission consent.
func ValidateBoundary(resume, job *types.CareerStructure, review BoundaryReview) error {
	_, err := prepareWithBlocks(resume, job, review, false)
	return err
}

// PrepareReviewedBlocks validates the complete saved boundary without granting
// ordering eligibility. Other operations must apply their own field/confirmation
// and transmission gates; Movable remains an ordering-only decision.
func PrepareReviewedBlocks(resume, job *types.CareerStructure, review BoundaryReview) (*Prepared, error) {
	return prepareWithBlocks(resume, job, review, false)
}
func PrepareWithBlocks(resume, job *types.CareerStructure, review BoundaryReview) (*Prepared, error) {
	return prepareWithBlocks(resume, job, review, true)
}
func prepareWithBlocks(resume, job *types.CareerStructure, review BoundaryReview, requireEligible bool) (*Prepared, error) {
	if !validStructure(resume, types.CareerResume) || !validStructure(job, types.CareerJob) || resume.ID == job.ID {
		return nil, ErrInvalid
	}
	p := &Prepared{resume: clone(resume), job: clone(job), groups: []Group{}, eligible: map[string]bool{}, requirements: map[string]bool{}}
	if review.ResumeID != resume.ID || review.ResumeRevision != resume.Revision || !reflect.DeepEqual(review.ResumeBasis, resume.Basis) || review.JobID != job.ID || review.JobRevision != job.Revision || !reflect.DeepEqual(review.JobBasis, job.Basis) {
		return nil, ErrInvalid
	}
	if len(review.Blocks) == 0 {
		return nil, ErrNoEligible
	}
	seen := map[string]bool{}
	for _, c := range p.resume.Claims {
		n := len(p.groups)
		if n == 0 || p.groups[n-1].ID != c.GroupID {
			if seen[c.GroupID] {
				return nil, ErrLayout
			}
			seen[c.GroupID] = true
			p.groups = append(p.groups, Group{ID: c.GroupID, Kind: c.Kind, Members: []types.CareerStructureClaim{}, Eligible: true})
			n++
		}
		g := &p.groups[n-1]
		if g.Kind != c.Kind {
			return nil, ErrInvalid
		}
		g.Members = append(g.Members, c)
		g.Eligible = g.Eligible && c.Status == "confirmed"
	}
	// A complete ordered partition is required: no omitted headings, contextual
	// groups, repeated/foreign IDs or hidden gaps. Membership order is immutable.
	sourceGroups := p.groups
	p.groups = []Group{}
	next := 0
	blockIDs := map[string]bool{}
	for _, block := range review.Blocks {
		if !id(block.ID) || blockIDs[block.ID] || (block.Movable && !block.Confirmed) || len(block.GroupIDs) == 0 {
			return nil, ErrInvalid
		}
		blockIDs[block.ID] = true
		g := Group{ID: block.ID, Members: []types.CareerStructureClaim{}, Eligible: block.Movable}
		for _, gid := range block.GroupIDs {
			if next >= len(sourceGroups) || sourceGroups[next].ID != gid {
				return nil, ErrInvalid
			}
			original := sourceGroups[next]
			if block.Movable && !original.Eligible {
				return nil, ErrNoEligible
			}
			if block.Movable {
				for _, claim := range original.Members {
					if !movableField(claim.Kind, claim.Field) {
						return nil, ErrInvalid
					}
				}
			}
			if g.Kind == "" {
				g.Kind = original.Kind
			} else if g.Kind != original.Kind {
				g.Kind = "reviewed_block"
			}
			g.Members = append(g.Members, original.Members...)
			next++
		}
		p.groups = append(p.groups, g)
		if g.Eligible {
			p.eligible[g.ID] = true
		}
	}
	if next != len(sourceGroups) {
		return nil, ErrInvalid
	}
	for _, c := range p.job.Claims {
		if c.Status == "confirmed" && c.Kind == "jd_requirement" {
			p.requirements[c.ID] = true
		}
	}
	if requireEligible && (len(p.eligible) == 0 || len(p.requirements) == 0) {
		return nil, ErrNoEligible
	}
	return p, nil
}
func (p *Prepared) ModelInput() ModelInput {
	result := ModelInput{Groups: []ModelGroup{}, Requirements: []Requirement{}}
	for _, g := range p.groups {
		if !g.Eligible {
			continue
		}
		m := ModelGroup{ID: g.ID, Kind: g.Kind, Members: []ModelMember{}}
		for _, c := range g.Members {
			m.Members = append(m.Members, ModelMember{ID: c.ID, Field: c.Field, Value: c.Value, Origin: c.Origin})
		}
		result.Groups = append(result.Groups, m)
	}
	for _, c := range p.job.Claims {
		if p.requirements[c.ID] {
			result.Requirements = append(result.Requirements, Requirement{ID: c.ID, Value: c.Value, Origin: c.Origin})
		}
	}
	return result
}
func (p *Prepared) Groups() []Group { return clone(p.groups) }
func (p *Prepared) Parse(raw []byte) (*Proposal, error) {
	if p == nil || len(raw) == 0 || len(raw) > MaxOutputBytes || !utf8.Valid(raw) || !validUnicodeEscapes(raw) {
		return nil, ErrInvalid
	}
	if err := uniqueJSON(raw); err != nil {
		return nil, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var output modelOutput
	if d.Decode(&output) != nil {
		return nil, ErrInvalid
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, ErrInvalid
	}
	if output.GroupOrder == nil || len(output.GroupOrder) != len(p.eligible) {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	for _, g := range output.GroupOrder {
		if !p.eligible[g] || seen[g] {
			return nil, ErrInvalid
		}
		seen[g] = true
	}
	links := map[string][]string{}
	for _, l := range output.RequirementLinks {
		if !p.eligible[l.GroupID] {
			return nil, ErrInvalid
		}
		if _, exists := links[l.GroupID]; exists {
			return nil, ErrInvalid
		}
		if l.RequirementIDs == nil || len(l.RequirementIDs) > len(p.requirements) {
			return nil, ErrInvalid
		}
		refs := map[string]bool{}
		for _, r := range l.RequirementIDs {
			if !p.requirements[r] || refs[r] {
				return nil, ErrInvalid
			}
			refs[r] = true
		}
		links[l.GroupID] = append([]string{}, l.RequirementIDs...)
	}
	proposal := &Proposal{ResumeID: p.resume.ID, ResumeRevision: p.resume.Revision, JobID: p.job.ID, JobRevision: p.job.Revision, Suggestions: []Suggestion{}, order: append([]string{}, output.GroupOrder...), prepared: p, validated: clone(output)}
	for rank, gid := range output.GroupOrder {
		for index, g := range p.groups {
			if g.ID == gid {
				refs := links[gid]
				if refs == nil {
					refs = []string{}
				}
				proposal.Suggestions = append(proposal.Suggestions, Suggestion{GroupID: gid, OriginalIndex: index, SuggestedRank: rank, RequirementIDs: refs, Status: "pending"})
			}
		}
	}
	return proposal, nil
}

// Preview uses only private validated order and pinned source, never the public
// mutable Suggestions/text. Decisions must cover every eligible group exactly.
func (p *Proposal) Preview(decisions []Decision) (*Preview, error) {
	if p == nil || p.prepared == nil || len(decisions) != len(p.order) {
		return nil, ErrInvalid
	}
	prepared := p.prepared
	statuses := map[string]string{}
	for _, d := range decisions {
		if !prepared.eligible[d.GroupID] || statuses[d.GroupID] != "" || (d.Status != "pending" && d.Status != "accepted" && d.Status != "rejected") {
			return nil, ErrInvalid
		}
		statuses[d.GroupID] = d.Status
	}
	out := &Preview{Groups: clone(prepared.groups), BeforeOrder: []string{}, AfterOrder: []string{}, Diff: []Move{}}
	byID := map[string]Group{}
	slots := []int{}
	for i, g := range prepared.groups {
		out.BeforeOrder = append(out.BeforeOrder, g.ID)
		byID[g.ID] = g
		if statuses[g.ID] == "accepted" {
			slots = append(slots, i)
		}
		if statuses[g.ID] == "pending" {
			out.PendingCount++
		}
	}
	k := 0
	for _, gid := range p.order {
		if statuses[gid] == "accepted" {
			out.Groups[slots[k]] = clone(byID[gid])
			k++
		}
	}
	after := map[string]int{}
	for i, g := range out.Groups {
		out.AfterOrder = append(out.AfterOrder, g.ID)
		after[g.ID] = i
	}
	for i, g := range prepared.groups {
		status := statuses[g.ID]
		reason := "not_eligible_preserved"
		if status == "pending" {
			reason = "pending_preserved"
		}
		if status == "rejected" {
			reason = "rejected_preserved"
		}
		if status == "accepted" {
			reason = "accepted_reordered"
			if after[g.ID] == i {
				reason = "accepted_no_visible_move"
			}
		}
		out.Diff = append(out.Diff, Move{GroupID: g.ID, Before: i, After: after[g.ID], Status: status, Reason: reason})
	}
	out.CanConfirm = out.PendingCount == 0
	// Preserved pending/rejected material is not silently promoted to an approved
	// export merely because its position was locked.
	for _, g := range out.Groups {
		for _, c := range g.Members {
			if c.Status != "confirmed" {
				out.CanConfirm = false
			}
		}
	}
	return out, nil
}

// SameSource lets persistence compare the exact private pins without accepting
// caller-supplied replacement text. It does not perform live authorization.
func (p *Prepared) SameSource(resume, job *types.CareerStructure) bool {
	if p == nil || !validStructure(resume, types.CareerResume) || !validStructure(job, types.CareerJob) {
		return false
	}
	a, _ := json.Marshal(p.resume)
	b, _ := json.Marshal(resume)
	c, _ := json.Marshal(p.job)
	d, _ := json.Marshal(job)
	return bytes.Equal(a, b) && bytes.Equal(c, d)
}

// ValidatedJSON returns only validated group order and JD IDs from private state.
// Store it alongside independently verified immutable source bindings. To restore,
// prepare the same live-authorized pinned source and Parse this JSON again.
// Public display Suggestions cannot alter this representation or Preview.
func (p *Proposal) ValidatedJSON() []byte {
	if p == nil || p.prepared == nil {
		return nil
	}
	b, _ := json.Marshal(p.validated)
	return b
}
