// Package careermatchreview validates explicit reviewer decisions against two
// already-authorized immutable structure revisions. It grants no authority,
// performs no semantic matching and never verifies qualifications. Repositories
// must separately enforce live source/current-member ownership under a lock.
package careermatchreview

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careermatch"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func canonical(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

// Pins contains only server-derived immutable identities. It deliberately does
// not make current-review state part of a historical snapshot.
func Pins(s *types.CareerMatchSources) (types.CareerMatchBasis, error) {
	if s == nil || s.Resume == nil || s.Job == nil || !canonical(s.Resume.ID) || !canonical(s.Job.ID) || s.Resume.Revision < 1 || s.Job.Revision < 1 || s.Resume.Basis.DocumentKind != types.CareerResume || s.Job.Basis.DocumentKind != types.CareerJob {
		return types.CareerMatchBasis{}, types.ErrCareerMatchInvalid
	}
	return types.CareerMatchBasis{Resume: types.CareerMatchPin{StructureID: s.Resume.ID, Revision: s.Resume.Revision, Source: s.Resume.Basis}, Job: types.CareerMatchPin{StructureID: s.Job.ID, Revision: s.Job.Revision, Source: s.Job.Basis}}, nil
}
func State(s *types.CareerMatchSources) types.CareerMatchReviewState {
	return types.CareerMatchReviewState{ResumeCurrentRevision: s.ResumeCurrentRevision, JobCurrentRevision: s.JobCurrentRevision, ResumeChanged: s.ResumeCurrentRevision != s.Resume.Revision, JobChanged: s.JobCurrentRevision != s.Job.Revision}
}
func Inputs(content types.CareerMatchContent) []types.CareerMatchAssessmentInput {
	result := make([]types.CareerMatchAssessmentInput, 0, len(content.Assessments))
	for _, row := range content.Assessments {
		v := row.CareerMatchAssessmentInput
		v.EvidenceClaimIDs = append([]string{}, v.EvidenceClaimIDs...)
		result = append(result, v)
	}
	return result
}
func validReason(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

// Build validates the exact (set, revision, claimID) identity by looking only in
// these pinned snapshots. Same UUIDs in another set/revision confer no support.
// initialize creates all-unknown weight1 decisions; complete updates may not
// omit a requirement or silently turn absence into a gap.
func Build(s *types.CareerMatchSources, inputs []types.CareerMatchAssessmentInput, initialize bool) (types.CareerMatchContent, error) {
	invalid := types.ErrCareerMatchInvalid
	limit := types.ErrCareerMatchLimit
	if _, err := Pins(s); err != nil {
		return types.CareerMatchContent{}, err
	}
	for _, source := range []*types.CareerStructure{s.Resume, s.Job} {
		if source.Basis.SchemaVersion != types.CareerStructureSchemaVersion || source.Basis.RulesetVersion != types.CareerStructureRulesetVersion {
			return types.CareerMatchContent{}, invalid
		}
		if len(source.Claims) > types.CareerStructureMaxClaims {
			return types.CareerMatchContent{}, limit
		}
	}
	if types.CareerMatchRubricVersion != careermatch.RubricVersion {
		return types.CareerMatchContent{}, invalid
	}
	confirmedResume := map[string]bool{}
	seenResume := map[string]bool{}
	for _, claim := range s.Resume.Claims {
		if !canonical(claim.ID) || seenResume[claim.ID] || (claim.Status != "proposed" && claim.Status != "confirmed" && claim.Status != "rejected") {
			return types.CareerMatchContent{}, invalid
		}
		seenResume[claim.ID] = true
		if claim.Kind == "jd_requirement" {
			return types.CareerMatchContent{}, invalid
		}
		if claim.Status == "confirmed" {
			confirmedResume[claim.ID] = true
		}
	}
	if len(confirmedResume) == 0 {
		return types.CareerMatchContent{}, invalid
	}
	selected := []string{}
	seenJob := map[string]bool{}
	selection := types.CareerMatchSelection{CareerMatchSelectionCounts: types.CareerMatchSelectionCounts{TotalJobClaims: len(s.Job.Claims)}, Excluded: []types.CareerMatchExclusion{}}
	for _, claim := range s.Job.Claims {
		if !canonical(claim.ID) || seenJob[claim.ID] {
			return types.CareerMatchContent{}, invalid
		}
		seenJob[claim.ID] = true
		reason := ""
		switch claim.Status {
		case "proposed":
			reason = "pending"
			selection.PendingCount++
		case "rejected":
			reason = "rejected"
			selection.RejectedCount++
		case "confirmed":
			if claim.Kind == "jd_requirement" {
				selected = append(selected, claim.ID)
			} else {
				reason = "confirmed_other"
				selection.ConfirmedOtherCount++
			}
		default:
			return types.CareerMatchContent{}, invalid
		}
		if reason != "" {
			selection.Excluded = append(selection.Excluded, types.CareerMatchExclusion{ClaimID: claim.ID, Reason: reason})
		}
	}
	selection.EligibleRequirementCount = len(selected)
	selection.ExcludedCount = len(selection.Excluded)
	if len(selected) == 0 {
		return types.CareerMatchContent{}, invalid
	}
	if len(selected) > types.CareerMatchMaxRequirements {
		return types.CareerMatchContent{}, limit
	}
	if initialize {
		if len(inputs) != 0 {
			return types.CareerMatchContent{}, invalid
		}
		inputs = make([]types.CareerMatchAssessmentInput, 0, len(selected))
		for _, id := range selected {
			inputs = append(inputs, types.CareerMatchAssessmentInput{RequirementID: id, Weight: 1, Status: careermatch.Unknown, EvidenceClaimIDs: []string{}, Reason: ""})
		}
	} else if inputs == nil || len(inputs) != len(selected) {
		return types.CareerMatchContent{}, invalid
	}
	eligible := map[string]bool{}
	for _, id := range selected {
		eligible[id] = true
	}
	decisions := map[string]types.CareerMatchAssessmentInput{}
	for _, in := range inputs {
		if !eligible[in.RequirementID] || !canonical(in.RequirementID) {
			return types.CareerMatchContent{}, invalid
		}
		if _, duplicate := decisions[in.RequirementID]; duplicate {
			return types.CareerMatchContent{}, invalid
		}
		if in.Weight < 1 || in.Weight > 5 || !validReason(in.Reason) {
			return types.CareerMatchContent{}, invalid
		}
		if utf8.RuneCountInString(in.Reason) > types.CareerMatchMaxReasonRunes || len(in.EvidenceClaimIDs) > types.CareerMatchMaxEvidence {
			return types.CareerMatchContent{}, limit
		}
		switch in.Status {
		case careermatch.Supported, careermatch.Partial:
			if len(in.EvidenceClaimIDs) == 0 || strings.TrimSpace(in.Reason) == "" {
				return types.CareerMatchContent{}, invalid
			}
		case careermatch.Gap:
			if len(in.EvidenceClaimIDs) != 0 || strings.TrimSpace(in.Reason) == "" {
				return types.CareerMatchContent{}, invalid
			}
		case careermatch.Unknown:
			if len(in.EvidenceClaimIDs) != 0 {
				return types.CareerMatchContent{}, invalid
			}
		default:
			return types.CareerMatchContent{}, invalid
		}
		seen := map[string]bool{}
		for _, id := range in.EvidenceClaimIDs {
			if !canonical(id) || !confirmedResume[id] || seen[id] {
				return types.CareerMatchContent{}, invalid
			}
			seen[id] = true
		}
		in.EvidenceClaimIDs = append([]string{}, in.EvidenceClaimIDs...)
		decisions[in.RequirementID] = in
	}
	requirements := make([]careermatch.Requirement, 0, len(selected))
	assessments := make([]careermatch.Assessment, 0, len(selected))
	for _, id := range selected {
		in, ok := decisions[id]
		if !ok {
			return types.CareerMatchContent{}, invalid
		}
		requirements = append(requirements, careermatch.Requirement{ID: id, Weight: in.Weight})
		assessments = append(assessments, careermatch.Assessment{RequirementID: id, Status: in.Status, EvidenceIDs: in.EvidenceClaimIDs})
	}
	score, err := careermatch.Evaluate(requirements, assessments)
	if err != nil {
		return types.CareerMatchContent{}, invalid
	}
	result := types.CareerMatchContent{RubricVersion: score.RubricVersion, Selection: selection, Assessments: make([]types.CareerMatchAssessment, 0, len(selected)), Totals: types.CareerMatchTotals{RequirementCount: score.RequirementCount, AssessedCount: score.AssessedCount, TotalWeight: score.TotalWeight, UnknownWeight: score.UnknownWeight, EarnedHalfUnits: score.EarnedHalfUnits, PossibleHalfUnits: score.PossibleHalfUnits, ScoreBasisPoints: score.ScoreBasisPoints, LowerBasisPoints: score.LowerBasisPoints, UpperBasisPoints: score.UpperBasisPoints, AssessedBasisPoints: score.AssessedBasisPoints}}
	for _, row := range score.Breakdown {
		result.Assessments = append(result.Assessments, types.CareerMatchAssessment{CareerMatchAssessmentInput: decisions[row.RequirementID], EarnedHalfUnits: row.EarnedHalfUnits, PossibleHalfUnits: row.PossibleHalfUnits})
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return types.CareerMatchContent{}, invalid
	}
	if len(encoded) > types.CareerMatchMaxSnapshotBytes {
		return types.CareerMatchContent{}, limit
	}
	return result, nil
}
